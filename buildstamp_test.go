package goapplib

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// buildStampServer serves /echo (unary), /fail (unary, an error) and /count (server streaming),
// each with StampBuild(id).
func buildStampServer(t *testing.T, id string) *httptest.Server {
	t.Helper()
	opt := connect.WithInterceptors(StampBuild(id))
	mux := http.NewServeMux()
	mux.Handle("/echo", connect.NewUnaryHandler("/echo", func(_ context.Context, r *connect.Request[wrapperspb.StringValue]) (*connect.Response[wrapperspb.StringValue], error) {
		return connect.NewResponse(r.Msg), nil
	}, opt))
	mux.Handle("/fail", connect.NewUnaryHandler("/fail", func(context.Context, *connect.Request[wrapperspb.StringValue]) (*connect.Response[wrapperspb.StringValue], error) {
		return nil, errors.New("no such design")
	}, opt))
	mux.Handle("/count", connect.NewServerStreamHandler("/count", func(_ context.Context, _ *connect.Request[wrapperspb.StringValue], s *connect.ServerStream[wrapperspb.StringValue]) error {
		return s.Send(wrapperspb.String("one"))
	}, opt))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestStampBuildNamesTheBuildOnEveryKindOfAnswer(t *testing.T) {
	srv := buildStampServer(t, "abc123")
	ctx := context.Background()

	echo := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](srv.Client(), srv.URL+"/echo")
	res, err := echo.CallUnary(ctx, connect.NewRequest(wrapperspb.String("hi")))
	if err != nil || res.Header().Get(BuildHeader) != "abc123" {
		t.Errorf("unary: %s = %q (%v), want abc123", BuildHeader, res.Header().Get(BuildHeader), err)
	}

	fail := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](srv.Client(), srv.URL+"/fail")
	_, err = fail.CallUnary(ctx, connect.NewRequest(wrapperspb.String("hi")))
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Meta().Get(BuildHeader) != "abc123" || cerr.Message() != "no such design" {
		t.Errorf("error: %v with meta %v; want the handler's message and %s abc123", err, cerr.Meta(), BuildHeader)
	}

	count := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](srv.Client(), srv.URL+"/count")
	stream, err := count.CallServerStream(ctx, connect.NewRequest(wrapperspb.String("hi")))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	for stream.Receive() {
	}
	if got := stream.ResponseHeader().Get(BuildHeader); got != "abc123" {
		t.Errorf("stream: %s = %q, want abc123", BuildHeader, got)
	}
}

func TestStampBuildWithNoIDSendsNoHeader(t *testing.T) {
	srv := buildStampServer(t, "")
	echo := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](srv.Client(), srv.URL+"/echo")
	res, err := echo.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("hi")))
	if err != nil || len(res.Header().Values(BuildHeader)) != 0 {
		t.Errorf("an unnamed build sent %s %v (%v), want none", BuildHeader, res.Header().Values(BuildHeader), err)
	}
}

func TestStampBuildHandlerStampsAPlainHandler(t *testing.T) {
	h := StampBuildHandler("abc123", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusNotFound || w.Header().Get(BuildHeader) != "abc123" {
		t.Errorf("got %d with %s %q, want 404 and abc123", w.Code, BuildHeader, w.Header().Get(BuildHeader))
	}
}
