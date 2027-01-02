package service_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/faustbrian/go-service/v3"
	"github.com/faustbrian/go-service/v3/serverhttp"
)

func TestGoHTTPRejectsDisabledJoinWithoutTakingTheListener(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	server, err := serverhttp.New(listener, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	role, err := service.New(service.Config{MaxTasks: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := role.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = role.Shutdown(t.Context()) }()
	for _, invalid := range []*serverhttp.Server{nil, server} {
		if err := role.GoHTTP("http", invalid, nil); !errors.Is(err, service.ErrInvalidConfig) {
			t.Fatalf("invalid server registration = %v", err)
		}
	}
	if err := role.Go("worker", func(context.Context) error { return nil }); err != nil {
		t.Fatalf("invalid registration consumed the only task slot: %v", err)
	}
	if err := listener.Close(); err != nil {
		t.Fatalf("listener ownership transferred on failure: %v", err)
	}
}

func TestGoHTTPRetainsDependenciesAfterListenerFailure(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	entered := make(chan struct{})
	notified := make(chan struct{})
	finalizing := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	handler := http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		close(entered)
		<-request.Context().Done()
		select {
		case <-notified:
		default:
			t.Error("connection canceled before HTTP failure notification")
		}
		close(finalizing)
		<-release
	})
	server, err := serverhttp.New(listener, handler, serverhttp.WithHandlerJoin(true))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	defer unblock()

	stopped := make(chan struct{})
	role, err := service.New(service.Config{MaxTasks: 1, Components: []service.Component{{
		Name: "dependency", Stop: func(context.Context) error {
			close(stopped)
			return nil
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := role.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := role.GoHTTP("http", server, func() {
		if role.Ready() {
			t.Error("still ready when serving failure was announced")
		}
		close(notified)
	}); err != nil {
		t.Fatal(err)
	}
	clientDone := requestHTTPTask(t, listener)
	receiveTestValue(t, entered)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	receiveTestValue(t, finalizing)
	receiveTestValue(t, role.Context().Done())
	wait, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := role.Shutdown(wait); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown while finalizer held = %v", err)
	}
	select {
	case <-stopped:
		t.Fatal("dependency retired during handler finalization")
	default:
	}
	if role.Ready() || !errors.Is(context.Cause(role.Context()), net.ErrClosed) {
		t.Fatalf("listener failure not published: ready=%v cause=%v", role.Ready(), context.Cause(role.Context()))
	}
	unblock()
	join, finish := context.WithTimeout(t.Context(), 2*time.Second)
	defer finish()
	if err := role.Shutdown(join); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("serving failure lost after retry: %v", err)
	}
	receiveTestValue(t, stopped)
	receiveTestValue(t, clientDone)
}

func TestGoHTTPKeepsTheFailureWhenNotificationPanics(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := serverhttp.New(listener, nil, serverhttp.WithHandlerJoin(true))
	if err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	role, err := service.New(service.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := role.GoHTTP("http", server, nil); !errors.Is(err, service.ErrInvalidState) {
		t.Fatalf("registration before Start = %v", err)
	}
	done := server.HandlersDone()
	select {
	case <-done:
		t.Fatal("registration failure revoked caller admission")
	default:
	}
	if err := role.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := role.GoHTTP("http", server, func() { panic("private listener detail") }); err != nil {
		t.Fatal(err)
	}
	receiveTestValue(t, role.Context().Done())
	err = shutdownTest(t, role, t.Context())
	var failure *service.PanicError
	if !errors.Is(err, net.ErrClosed) || !errors.As(err, &failure) {
		t.Fatalf("lost listener failure or hook panic: %v", err)
	}
	receiveTestValue(t, done)
}

func TestGoHTTPDrainsWithTheConfiguredRequestContext(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	owned := &closeObservedListener{Listener: listener, closed: make(chan struct{})}
	defer func() { _ = owned.Close() }()
	admitted := make(chan struct{})
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		close(admitted)
		<-owned.closed
		if request.Context().Err() != nil {
			t.Error("admitted request lost its detached context during grace")
		}
		writer.WriteHeader(http.StatusAccepted)
	})
	server, err := serverhttp.New(owned, handler, serverhttp.WithHandlerJoin(true),
		serverhttp.WithConnContext(func(ctx context.Context, _ net.Conn) context.Context {
			return context.WithoutCancel(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	role, err := service.New(service.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := role.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := role.GoHTTP("http", server, func() { t.Error("ordinary shutdown signaled failure") }); err != nil {
		t.Fatal(err)
	}

	result := requestHTTPTask(t, listener)
	receiveTestValue(t, admitted)
	if err := shutdownTest(t, role, t.Context()); err != nil {
		t.Fatal(err)
	}
	if status := receiveTestValue(t, result); status != http.StatusAccepted {
		t.Fatalf("admitted response = %d, want 202", status)
	}
}

func requestHTTPTask(t *testing.T, listener net.Listener) <-chan int {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 4 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+listener.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan int, 1)
	go func() {
		defer client.CloseIdleConnections()
		response, err := client.Do(req)
		if err != nil {
			result <- 0
			return
		}
		_ = response.Body.Close()
		result <- response.StatusCode
	}()
	return result
}
