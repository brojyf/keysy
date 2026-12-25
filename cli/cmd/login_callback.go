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

type callbackServer struct {
	server   *http.Server
	port     int
	results  chan callbackResult
	finished chan struct{}
	outcome  string
}

func startCallback(challenge, donePage string) (*callbackServer, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	callback := &callbackServer{
		port:     listener.Addr().(*net.TCPAddr).Port,
		results:  make(chan callbackResult, 1),
		finished: make(chan struct{}),
		outcome:  "signed-in",
	}
	callback.server = &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if r.Method != http.MethodGet || r.URL.Path != "/callback" || query.Get("state") != challenge {
				http.NotFound(w, r)
				return
			}
			result := callbackResult{code: query.Get("code")}
			if query.Get("error") == "access_denied" {
				result.err = errCanceled
			} else if query.Has("error") {
				result.err = errors.New("Google did not complete the sign-in; run `keysy login` again")
			}
			select {
			case callback.results <- result:
			default:
			}
			<-callback.finished
			http.Redirect(w, r, donePage+"?result="+callback.outcome, http.StatusFound)
		}),
	}
	go callback.server.Serve(listener)
	return callback, nil
}

func (s *callbackServer) finish(err error) {
	if errors.Is(err, errCanceled) {
		s.outcome = "canceled"
	} else if err != nil {
		s.outcome = "failed"
	}
	close(s.finished)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
}
