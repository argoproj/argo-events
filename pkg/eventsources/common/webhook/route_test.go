package webhook

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"

	eventsourcecommon "github.com/argoproj/argo-events/pkg/eventsources/common"
)

const testTimeout = 5 * time.Second

// newTestController returns a controller whose server for the fake route is marked as started,
// so that no port is opened.
func newTestController(route *Route) *Controller {
	ctrl := NewController()
	ctrl.ActiveServerHandlers[route.Context.Port] = mux.NewRouter()
	return ctrl
}

func TestRouteActiveIsSafeForConcurrentUse(t *testing.T) {
	route := GetFakeRoute()
	router := &FakeRouter{route: route}
	ctrl := newTestController(route)
	go ProcessRouteStatus(ctrl)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	seenActive := make(chan struct{})
	seenInactive := make(chan struct{})
	go func() {
		// what the request handlers do while the route is started and stopped
		for !route.Active.Load() {
			time.Sleep(time.Millisecond)
		}
		close(seenActive)
		for route.Active.Load() {
			time.Sleep(time.Millisecond)
		}
		close(seenInactive)
	}()

	stopped := make(chan error, 1)
	go func() {
		stopped <- ManageRoute(ctx, router, ctrl, func([]byte, ...eventsourcecommon.Option) error { return nil })
	}()

	waitFor(t, seenActive, "the route to become active")
	cancel()
	waitFor(t, seenInactive, "the route to become inactive")
	if err := <-stopped; err != nil {
		t.Fatalf("ManageRoute() = %v", err)
	}
}

func TestDispatchEvent(t *testing.T) {
	tests := []struct {
		name        string
		dispatchErr error
		wantStatus  int
	}{
		{name: "dispatched", wantStatus: http.StatusOK},
		{name: "dispatch failed", dispatchErr: errors.New("no event bus"), wantStatus: http.StatusInternalServerError},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			route := GetFakeRoute()
			defer close(route.StopChan)
			go manageRouteChannels(&FakeRouter{route: route}, func([]byte, ...eventsourcecommon.Option) error { return test.dispatchErr })

			writer := httptest.NewRecorder()
			DispatchEvent(route, []byte("{}"), route.Logger, writer)
			if writer.Code != test.wantStatus {
				t.Errorf("status = %d, want %d", writer.Code, test.wantStatus)
			}
		})
	}
}

func TestDispatchEventReturnsWhenRouteStops(t *testing.T) {
	route := GetFakeRoute()
	router := &FakeRouter{route: route}
	ctrl := newTestController(route)
	go ProcessRouteStatus(ctrl)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The first event keeps the route busy, so that the next one waits for the dispatch channel.
	busy := make(chan struct{})
	release := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = ManageRoute(ctx, router, ctrl, func([]byte, ...eventsourcecommon.Option) error {
			close(busy)
			<-release
			return errors.New("stopping")
		})
	}()

	dispatch := func() (*httptest.ResponseRecorder, chan struct{}) {
		writer := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			DispatchEvent(route, []byte("{}"), route.Logger, writer)
		}()
		return writer, done
	}

	_, first := dispatch()
	waitFor(t, busy, "the first event to be dispatched")

	second, secondDone := dispatch()
	cancel()
	waitFor(t, secondDone, "the waiting request to return")
	if second.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", second.Code, http.StatusInternalServerError)
	}

	select {
	case <-stopped:
		t.Error("ManageRoute returned before the first event was dispatched")
	default:
	}
	close(release)
	waitFor(t, first, "the first request to return")
	waitFor(t, stopped, "ManageRoute to return")
}

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(testTimeout):
		t.Fatalf("timed out waiting for %s", what)
	}
}
