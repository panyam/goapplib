package azblob

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/panyam/goapplib/storage/mounts"
)

// Event Grid delivers a storage account's blob events to a webhook (agni issue 1910). A delivery is
// one of three things:
//
//   - a subscription validation, when the subscription is made, which the endpoint answers by
//     echoing its code (Validation);
//   - with the CloudEvents schema, an OPTIONS request first, which ValidateOptions answers;
//   - a batch of events, of which BlobCreated and BlobDeleted become Changes.
//
// Event Grid can't sign a delivery the way SNS does. An app proves the sender with a secret in the
// subscription's endpoint URL, or with Entra ID authentication on the subscription, before it
// trusts what ParseEventGrid returns.

// The event types a delivery may carry, in the Event Grid schema and in CloudEvents.
const (
	eventValidation  = "Microsoft.EventGrid.SubscriptionValidationEvent"
	eventBlobCreated = "Microsoft.Storage.BlobCreated"
	eventBlobDeleted = "Microsoft.Storage.BlobDeleted"
)

// Delivery is what one Event Grid delivery asks of the endpoint.
type Delivery struct {
	// Validation is the code of a subscription validation. The endpoint answers 200 with
	// ValidationResponse(Validation) as its body.
	Validation string

	// Changes are the blobs created or removed, each named as a Source such as
	// "azblob://acct/designs/boards/gw/design.yaml", so Registry.Following finds every mount whose
	// prefix holds it. Ref and Version are empty, since a bucket mount has none.
	Changes []mounts.Change
}

// event is one Event Grid event, in either schema. The Event Grid schema names the type eventType
// and the account topic. CloudEvents names them type and source.
type event struct {
	EventType string `json:"eventType"`
	Type      string `json:"type"`
	Topic     string `json:"topic"`
	Source    string `json:"source"`
	Subject   string `json:"subject"`
	Data      struct {
		ValidationCode string `json:"validationCode"`
		URL            string `json:"url"`
	} `json:"data"`
}

func (e event) kind() string {
	if e.EventType != "" {
		return e.EventType
	}
	return e.Type
}

// ParseEventGrid reads one Event Grid delivery's body. It takes a JSON array of events, or a single
// CloudEvent. Events of other types are skipped. A body that isn't Event Grid JSON returns
// mounts.ErrInvalidArgument.
func ParseEventGrid(body []byte) (Delivery, error) {
	var evs []event
	if err := json.Unmarshal(body, &evs); err != nil {
		var one event
		if err1 := json.Unmarshal(body, &one); err1 != nil {
			return Delivery{}, fmt.Errorf("%w: not an Event Grid delivery: %v", mounts.ErrInvalidArgument, err)
		}
		evs = []event{one}
	}
	var d Delivery
	for _, e := range evs {
		switch e.kind() {
		case eventValidation:
			d.Validation = e.Data.ValidationCode
		case eventBlobCreated, eventBlobDeleted:
			src, err := blobSource(e)
			if err != nil {
				return Delivery{}, err
			}
			d.Changes = append(d.Changes, mounts.Change{Source: src})
		}
	}
	return d, nil
}

// ValidationResponse is the body that answers a subscription validation with code.
func ValidationResponse(code string) []byte {
	b, _ := json.Marshal(map[string]string{"validationResponse": code})
	return b
}

// blobSource names the blob an event is about, from its account and its subject,
// "/blobServices/default/containers/<container>/blobs/<path>". The account comes from the topic,
// ".../storageAccounts/<account>", or from the blob's URL.
func blobSource(e event) (string, error) {
	rest, ok := strings.CutPrefix(e.Subject, "/blobServices/default/containers/")
	cont, blob, ok2 := strings.Cut(rest, "/blobs/")
	if !ok || !ok2 || cont == "" || blob == "" {
		return "", fmt.Errorf("%w: Event Grid subject %q names no blob", mounts.ErrInvalidArgument, e.Subject)
	}
	account := ""
	topic := e.Topic
	if topic == "" {
		topic = e.Source
	}
	if _, a, found := strings.Cut(topic, "/storageAccounts/"); found {
		account, _, _ = strings.Cut(a, "/")
	}
	if account == "" && e.Data.URL != "" {
		if u, err := url.Parse(e.Data.URL); err == nil {
			account, _, _ = strings.Cut(u.Hostname(), ".")
		}
	}
	if account == "" {
		return "", fmt.Errorf("%w: Event Grid event for %q names no storage account", mounts.ErrInvalidArgument, e.Subject)
	}
	return "azblob://" + account + "/" + cont + "/" + blob, nil
}

// ValidateOptions answers the CloudEvents webhook handshake, an OPTIONS request carrying
// WebHook-Request-Origin, by allowing that origin. It reports whether r was the handshake, so a
// handler answers nothing more. origins, when set, are the only origins it allows, such as
// "eventgrid.azure.net".
func ValidateOptions(w http.ResponseWriter, r *http.Request, origins ...string) bool {
	if r.Method != http.MethodOptions {
		return false
	}
	origin := r.Header.Get("WebHook-Request-Origin")
	if origin == "" {
		return false
	}
	if len(origins) > 0 {
		allowed := false
		for _, o := range origins {
			allowed = allowed || strings.EqualFold(o, origin)
		}
		if !allowed {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return true
		}
	}
	w.Header().Set("WebHook-Allowed-Origin", origin)
	w.WriteHeader(http.StatusOK)
	return true
}
