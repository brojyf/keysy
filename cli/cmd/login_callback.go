package cmd

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

type callbackResult struct {
	code string
	err  error
}

func startCallback(challenge, donePage string) (port int, results <-chan callbackResult, stop func(), err error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, nil, nil, err
	}
	received := make(chan callbackResult, 1)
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
				result.err = errors.New("sign-in was canceled")
			}
			select {
			case received <- result:
			default:
			}
			http.Redirect(w, r, donePage, http.StatusFound)
		}),
	}
	go server.Serve(listener)
	return listener.Addr().(*net.TCPAddr).Port, received, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}, nil
}
