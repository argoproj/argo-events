package cmd

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aev1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
	"github.com/argoproj/argo-events/pkg/shared/logging"
)

func jetStreamBus(tls *aev1.TLSConfig) *aev1.EventBus {
	return &aev1.EventBus{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "default"},
		Status: aev1.EventBusStatus{Config: aev1.BusConfig{JetStream: &aev1.JetStreamConfig{
			URL: "nats://eventbus-default-js-svc.ns.svc:4222",
			TLS: tls,
		}}},
	}
}

func TestBusConfigChanged(t *testing.T) {
	p := busConfigChanged()
	before := jetStreamBus(nil)

	assert.True(t, p.Update(event.TypedUpdateEvent[*aev1.EventBus]{
		ObjectOld: before,
		ObjectNew: jetStreamBus(&aev1.TLSConfig{InsecureSkipVerify: true}),
	}), "adding TLS settings to the bus config")

	relabeled := jetStreamBus(nil)
	relabeled.Labels = map[string]string{"a": "b"}
	assert.False(t, p.Update(event.TypedUpdateEvent[*aev1.EventBus]{ObjectOld: before, ObjectNew: relabeled}),
		"an update that leaves the bus config alone")

	assert.False(t, p.Create(event.TypedCreateEvent[*aev1.EventBus]{Object: before}))
	assert.False(t, p.Delete(event.TypedDeleteEvent[*aev1.EventBus]{Object: before}))
}

func TestObjectsOnBus(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, aev1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&aev1.Sensor{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "implicit-default"}},
		&aev1.Sensor{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "other-bus"}, Spec: aev1.SensorSpec{EventBusName: "other"}},
		&aev1.Sensor{ObjectMeta: metav1.ObjectMeta{Namespace: "elsewhere", Name: "other-namespace"}},
		&aev1.EventSource{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "explicit-default"}, Spec: aev1.EventSourceSpec{EventBusName: "default"}},
		&aev1.EventSource{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "other-bus"}, Spec: aev1.EventSourceSpec{EventBusName: "other"}},
	).Build()
	logger := logging.NewArgoEventsLogger()
	bus := jetStreamBus(nil)

	assert.Equal(t,
		[]reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "implicit-default"}}},
		sensorsOnBus(c, logger)(context.Background(), bus))
	assert.Equal(t,
		[]reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "explicit-default"}}},
		eventSourcesOnBus(c, logger)(context.Background(), bus))
}
