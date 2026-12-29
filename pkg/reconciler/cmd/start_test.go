package cmd

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/argoproj/argo-events/pkg/reconciler/eventbus"
)

func TestDurationFromEnv(t *testing.T) {
	const env = "ARGO_EVENTS_TEST_DURATION"

	d, err := durationFromEnv(env)
	require.NoError(t, err)
	assert.Nil(t, d, "unset variable keeps the default")

	t.Setenv(env, "")
	d, err = durationFromEnv(env)
	require.NoError(t, err)
	assert.Nil(t, d, "empty variable keeps the default")

	t.Setenv(env, "30s")
	d, err = durationFromEnv(env)
	require.NoError(t, err)
	require.NotNil(t, d)
	assert.Equal(t, 30*time.Second, *d)

	for _, bad := range []string{"30", "soon", "0s", "-5s"} {
		t.Setenv(env, bad)
		_, err = durationFromEnv(env)
		assert.ErrorContains(t, err, env, bad)
	}
}

func TestControllerCacheListWatch(t *testing.T) {
	const (
		configMapKind = "ConfigMap"
		serviceKind   = "Service"
	)

	for _, tc := range []struct {
		name         string
		opts         ArgoEventsControllerOpts
		object       client.Object
		kind         string
		path         string
		wantSelector string
	}{
		{
			name:         "cluster scoped ConfigMaps",
			object:       &corev1.ConfigMap{},
			kind:         configMapKind,
			path:         "/api/v1/configmaps",
			wantSelector: "controller=" + eventbus.ControllerName,
		},
		{
			name:         "namespaced ConfigMaps",
			opts:         ArgoEventsControllerOpts{Namespaced: true, ManagedNamespace: "argo-events"},
			object:       &corev1.ConfigMap{},
			kind:         configMapKind,
			path:         "/api/v1/namespaces/argo-events/configmaps",
			wantSelector: "controller=" + eventbus.ControllerName,
		},
		{
			name:   "cluster scoped Services unchanged",
			object: &corev1.Service{},
			kind:   serviceKind,
			path:   "/api/v1/services",
		},
		{
			name:   "namespaced Services unchanged",
			opts:   ArgoEventsControllerOpts{Namespaced: true, ManagedNamespace: "argo-events"},
			object: &corev1.Service{},
			kind:   serviceKind,
			path:   "/api/v1/namespaces/argo-events/services",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			scheme := runtime.NewScheme()
			require.NoError(t, corev1.AddToScheme(scheme))
			mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{corev1.SchemeGroupVersion})
			mapper.Add(corev1.SchemeGroupVersion.WithKind(configMapKind), meta.RESTScopeNamespace)
			mapper.Add(corev1.SchemeGroupVersion.WithKind(serviceKind), meta.RESTScopeNamespace)

			// Exercise controller-runtime's real ListWatch against an HTTP
			// endpoint, not just the cache options or an in-memory fake client.
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				assert.Equal(t, http.MethodGet, req.Method)
				assert.Equal(t, tc.path, req.URL.Path)
				assert.Equal(t, tc.wantSelector, req.URL.Query().Get("labelSelector"))
				w.Header().Set("Content-Type", "application/json")
				if req.URL.Query().Get("watch") == "true" {
					_, _ = fmt.Fprintf(w, `{"type":"BOOKMARK","object":{"apiVersion":"v1","kind":%q,"metadata":{"resourceVersion":"1"}}}`+"\n", tc.kind)
					return
				}
				_, _ = fmt.Fprintf(w, `{"apiVersion":"v1","kind":%q,"metadata":{"resourceVersion":"1"},"items":[]}`, tc.kind+"List")
			}))
			defer server.Close()

			opts := controllerCacheOptions(tc.opts)
			opts.Scheme = scheme
			opts.Mapper = mapper
			var watchers []toolscache.ListerWatcher
			opts.NewInformer = func(lw toolscache.ListerWatcher, obj runtime.Object, resync time.Duration, indexers toolscache.Indexers) toolscache.SharedIndexInformer {
				watchers = append(watchers, lw)
				return toolscache.NewSharedIndexInformer(lw, obj, resync, indexers)
			}
			c, err := cache.New(&rest.Config{Host: server.URL}, opts)
			require.NoError(t, err)
			_, err = c.GetInformer(ctx, tc.object, cache.BlockUntilSynced(false))
			require.NoError(t, err)
			require.Len(t, watchers, 1)

			lw := toolscache.ToListerWatcherWithContext(watchers[0])
			_, err = lw.ListWithContext(ctx, metav1.ListOptions{})
			require.NoError(t, err)
			watcher, err := lw.WatchWithContext(ctx, metav1.ListOptions{ResourceVersion: "1"})
			require.NoError(t, err)
			watcher.Stop()
		})
	}
}
