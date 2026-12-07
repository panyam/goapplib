package goapplib

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
)

// BuildHeader is the response header StampBuild and StampBuildHandler set to the server's build id.
// A page on another origin can read it only if the server's CORS answer lists it in
// Access-Control-Expose-Headers.
const BuildHeader = "X-Build-Id"

// StampBuild returns a Connect handler interceptor that names the build in every answer, in
// BuildHeader (#282). Say a page gets answers from two servers mid-deploy, or from a server and its
// own wasm worker. With the header, it can tell which build computed each answer. tsappkit's
// BuildWatch records them and reports when a page has seen two builds.
//
// Pass buildid.ID(), stamped into both the server and the wasm build. A worker that runs Connect
// handlers with this interceptor then names its build too.
//
// It stamps unary answers, the header of a streamed answer, and an error's metadata, so a failed
// call names its build as well. An error that isn't a *connect.Error is wrapped in one with the
// same code and message. With id "" it does nothing, since "" names no build.
func StampBuild(id string) connect.Interceptor {
	return buildStamp(id)
}

type buildStamp string

func (id buildStamp) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	if id == "" {
		return next
	}
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		res, err := next(ctx, req)
		if req.Spec().IsClient {
			return res, err
		}
		if err != nil {
			var cerr *connect.Error
			if !errors.As(err, &cerr) {
				cerr = connect.NewError(connect.CodeOf(err), err)
			}
			cerr.Meta().Set(BuildHeader, string(id))
			return nil, cerr
		}
		res.Header().Set(BuildHeader, string(id))
		return res, nil
	}
}

func (id buildStamp) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (id buildStamp) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	if id == "" {
		return next
	}
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		conn.ResponseHeader().Set(BuildHeader, string(id))
		return next(ctx, conn)
	}
}

// StampBuildHandler sets BuildHeader to id on every answer next gives, for handlers that aren't
// Connect services. With id "" it returns next.
func StampBuildHandler(id string, next http.Handler) http.Handler {
	if id == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(BuildHeader, id)
		next.ServeHTTP(w, r)
	})
}
