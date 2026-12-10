package api

import (
	"bytes"
	"context"
	"errors"
	"log"
	"maps"
	"net/http"
	"time"
)

const DefaultRequestTimeout = 2 * time.Second

const timeoutMessage = "request timed out or was canceled"

func RequestTimeout(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		// A handler may be blocked reading a request body when its context expires.
		controller := http.NewResponseController(w)
		deadline, _ := ctx.Deadline()
		readDeadlineSet := r.ContentLength != 0 && controller.SetReadDeadline(deadline) == nil

		// Only the handler writes to the buffer. A late response cannot overwrite a 504.
		response := &bufferedResponse{header: make(http.Header)}
		done := make(chan any, 1)
		go func() {
			defer func() { done <- recover() }()
			next.ServeHTTP(response, r.WithContext(ctx))
		}()

		select {
		case panicValue := <-done:
			if panicValue != nil {
				panic(panicValue)
			}
		case <-ctx.Done():
		}
		if writeTimeoutError(w, ctx.Err()) {
			return
		}
		if readDeadlineSet {
			_ = controller.SetReadDeadline(time.Time{})
		}

		maps.Copy(w.Header(), response.header)
		if response.status != 0 {
			w.WriteHeader(response.status)
		}
		if _, err := response.body.WriteTo(w); err != nil {
			log.Printf("write response: %v", err)
		}
	})
}

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *bufferedResponse) Header() http.Header { return w.header }

func (w *bufferedResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *bufferedResponse) Write(body []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(body)
}

func writeTimeoutError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
		return true
	}
	return false
}

func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

func JSONContentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentTypeJSON)
		next.ServeHTTP(w, r)
	})
}
