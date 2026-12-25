package cmd

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

var errCanceled = errors.New("sign-in was canceled")

type callbackResult struct {
	code string
	err  error
}

func startCallback(challenge, donePage string) (port int, results <-chan callbackResult, finish func(error), err error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, nil, nil, err
	}
	received := make(chan callbackResult, 1)
	finished := make(chan struct{})
	outcome := "signed-in"
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if r.Method != http.MethodGet || r.URL.Path != "/callback" || query.Get("state") != challenge {
				http.NotFound(w, r)
				return
			}
			result := callbackResult{code: query.Get("code")}
			if query.Has("error") {
				result.err = errCanceled
			}
			select {
			case received <- result:
			default:
			}
			<-finished
			http.Redirect(w, r, donePage+"?result="+outcome, http.StatusFound)
		}),
	}
	go server.Serve(listener)
	return listener.Addr().(*net.TCPAddr).Port, received, func(err error) {
		if errors.Is(err, errCanceled) {
			outcome = "canceled"
		} else if err != nil {
			outcome = "failed"
		}
		close(finished)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}, nil
}
