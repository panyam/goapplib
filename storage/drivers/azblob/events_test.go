package azblob_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/panyam/goapplib/storage/drivers/azblob"
	"github.com/panyam/goapplib/storage/mounts"
)

// A subscription validation is answered by echoing its code (agni issue 1910).
// See: https://learn.microsoft.com/en-us/azure/event-grid/webhook-event-delivery
func TestEventGridValidation(t *testing.T) {
	d, err := azblob.ParseEventGrid([]byte(`[{"id":"1","eventType":"Microsoft.EventGrid.SubscriptionValidationEvent","subject":"","data":{"validationCode":"512d38b6-c7b8-40c8-89fe-f46f9e9622b6"},"dataVersion":"1"}]`))
	if err != nil || d.Validation != "512d38b6-c7b8-40c8-89fe-f46f9e9622b6" || len(d.Changes) != 0 {
		t.Fatalf("ParseEventGrid(validation) = %+v, %v", d, err)
	}
	var body map[string]string
	if err := json.Unmarshal(azblob.ValidationResponse(d.Validation), &body); err != nil || body["validationResponse"] != d.Validation {
		t.Errorf("the validation answer is %v, %v", body, err)
	}
}

// BlobCreated and BlobDeleted name the blob as a source under its container, in either schema, so a
// mount whose prefix holds it follows the change. Other event types are skipped.
// See: https://learn.microsoft.com/en-us/azure/event-grid/event-schema-blob-storage
func TestEventGridBlobEventsBecomeChanges(t *testing.T) {
	grid := `[
	 {"topic":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/acct","subject":"/blobServices/default/containers/designs/blobs/boards/gw/design.yaml","eventType":"Microsoft.Storage.BlobCreated","data":{"url":"https://acct.blob.core.windows.net/designs/boards/gw/design.yaml"}},
	 {"topic":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/acct","subject":"/blobServices/default/containers/designs/blobs/boards/gw/old.edn","eventType":"Microsoft.Storage.BlobDeleted","data":{}},
	 {"topic":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/acct","subject":"/blobServices/default/containers/designs/blobs/x","eventType":"Microsoft.Storage.BlobTierChanged","data":{}}
	]`
	d, err := azblob.ParseEventGrid([]byte(grid))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"azblob://acct/designs/boards/gw/design.yaml", "azblob://acct/designs/boards/gw/old.edn"}
	if len(d.Changes) != len(want) {
		t.Fatalf("changes = %+v; want %v", d.Changes, want)
	}
	for i, c := range d.Changes {
		if c.Source != want[i] || c.Ref != "" || c.Version != "" {
			t.Errorf("change %d = %+v; want source %s and no ref", i, c, want[i])
		}
	}
	cloud := `{"specversion":"1.0","type":"Microsoft.Storage.BlobCreated","source":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/acct","subject":"/blobServices/default/containers/designs/blobs/a.txt","data":{"url":"https://acct.blob.core.windows.net/designs/a.txt"}}`
	if d, err := azblob.ParseEventGrid([]byte(cloud)); err != nil || len(d.Changes) != 1 || d.Changes[0].Source != "azblob://acct/designs/a.txt" {
		t.Errorf("a CloudEvent gave %+v, %v", d, err)
	}
	if _, err := azblob.ParseEventGrid([]byte(`not json`)); !errors.Is(err, mounts.ErrInvalidArgument) {
		t.Errorf("a body that isn't JSON gave %v; want ErrInvalidArgument", err)
	}
}

// A change to a blob reaches the mounts whose prefix holds it, through the driver's ContainsSource.
func TestABlobChangeMatchesTheMountAboveIt(t *testing.T) {
	d := azblob.New(nil)
	if !d.ContainsSource("azblob://acct/designs/boards", "azblob://acct/designs/boards/gw/design.yaml") {
		t.Error("a mount of designs/boards doesn't follow a change under it")
	}
	if d.ContainsSource("azblob://acct/designs/board", "azblob://acct/designs/boards/gw/design.yaml") {
		t.Error("a mount of designs/board follows a change under designs/boards")
	}
}

// The CloudEvents handshake allows the origin that asks, or refuses one outside the allowed list.
func TestValidateOptions(t *testing.T) {
	r := httptest.NewRequest(http.MethodOptions, "/hooks/azure", nil)
	r.Header.Set("WebHook-Request-Origin", "eventgrid.azure.net")
	w := httptest.NewRecorder()
	if !azblob.ValidateOptions(w, r, "eventgrid.azure.net") || w.Code != http.StatusOK || w.Header().Get("WebHook-Allowed-Origin") != "eventgrid.azure.net" {
		t.Errorf("the handshake answered %d with %q", w.Code, w.Header().Get("WebHook-Allowed-Origin"))
	}
	w = httptest.NewRecorder()
	if !azblob.ValidateOptions(w, r, "other.example") || w.Code != http.StatusForbidden {
		t.Errorf("an origin outside the list answered %d; want 403", w.Code)
	}
	if azblob.ValidateOptions(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/hooks/azure", nil)) {
		t.Error("a POST was taken for the handshake")
	}
}
