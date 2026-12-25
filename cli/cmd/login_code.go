package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/brojyf/keysy/cli/internal/api"
)

type signInCode struct {
	value  string
	pasted bool
	err    error
}

func startCallback(challenge, donePage string, codes chan<- signInCode) (port int, stop func(), err error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, nil, err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if r.Method != http.MethodGet || r.URL.Path != "/callback" || query.Get("state") != challenge {
				http.NotFound(w, r)
				return
			}
			code := signInCode{value: query.Get("code")}
			if query.Has("error") {
				code.err = errors.New("sign-in was canceled")
			}
			select {
			case codes <- code:
			case <-r.Context().Done():
				return
			}
			http.Redirect(w, r, donePage, http.StatusFound)
		}),
	}
	go server.Serve(listener)
	return listener.Addr().(*net.TCPAddr).Port, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}, nil
}

func readPastedCodes(ctx context.Context, stdin io.Reader, codes chan<- signInCode, browserOpen bool) {
	lines := bufio.NewScanner(stdin)
	send := func(code signInCode) {
		select {
		case codes <- code:
		case <-ctx.Done():
		}
	}
	for lines.Scan() {
		send(signInCode{value: strings.TrimSpace(lines.Text()), pasted: true})
	}
	if !browserOpen {
		send(signInCode{err: errors.Join(errors.New("no code entered"), lines.Err())})
	}
}

func exchangeCode(ctx context.Context, client api.Client, verifier string, codes <-chan signInCode, stderr io.Writer) (api.Session, error) {
	for {
		fmt.Fprint(stderr, "Code: ")
		code := <-codes
		if !code.pasted {
			fmt.Fprintln(stderr)
		}
		if code.err != nil {
			return api.Session{}, code.err
		}
		if code.value == "" {
			continue
		}
		session, err := client.ExchangeCode(ctx, verifier, code.value)
		if !api.IsCode(err, "CLI_CODE_WRONG") {
			return session, err
		}
		fmt.Fprintln(stderr, err)
	}
}
