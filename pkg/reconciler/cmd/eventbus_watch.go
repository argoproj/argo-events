package cmd

import (
	"context"

	"go.uber.org/zap"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aev1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

// busConfigChanged passes EventBus updates that change status.config.
// EventSource and Sensor Deployments embed a copy of it (EVENTBUS_CONFIG), so
// when it changes, for example when an upgraded controller adds TLS settings,
// they must be re-rendered or they keep connecting with the old settings.
func busConfigChanged() predicate.TypedPredicate[*aev1.EventBus] {
	return predicate.TypedFuncs[*aev1.EventBus]{
		CreateFunc:  func(event.TypedCreateEvent[*aev1.EventBus]) bool { return false },
		DeleteFunc:  func(event.TypedDeleteEvent[*aev1.EventBus]) bool { return false },
		GenericFunc: func(event.TypedGenericEvent[*aev1.EventBus]) bool { return false },
		UpdateFunc: func(e event.TypedUpdateEvent[*aev1.EventBus]) bool {
			return !equality.Semantic.DeepEqual(e.ObjectOld.Status.Config, e.ObjectNew.Status.Config)
		},
	}
}

func eventBusNameOrDefault(name string) string {
	if name == "" {
		return aev1.DefaultEventBusName
	}
	return name
}

// eventSourcesOnBus lists the EventSources that use the given EventBus.
func eventSourcesOnBus(c client.Client, logger *zap.SugaredLogger) func(context.Context, *aev1.EventBus) []reconcile.Request {
	return func(ctx context.Context, eb *aev1.EventBus) []reconcile.Request {
		var list aev1.EventSourceList
		if err := c.List(ctx, &list, client.InNamespace(eb.Namespace)); err != nil {
			logger.Errorw("Failed to list EventSources for EventBus change", "namespace", eb.Namespace, "eventBus", eb.Name, zap.Error(err))
			return nil
		}
		var reqs []reconcile.Request
		for _, es := range list.Items {
			if eventBusNameOrDefault(es.Spec.EventBusName) == eb.Name {
				reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: es.Namespace, Name: es.Name}})
			}
		}
		return reqs
	}
}

// sensorsOnBus lists the Sensors that use the given EventBus.
func sensorsOnBus(c client.Client, logger *zap.SugaredLogger) func(context.Context, *aev1.EventBus) []reconcile.Request {
	return func(ctx context.Context, eb *aev1.EventBus) []reconcile.Request {
		var list aev1.SensorList
		if err := c.List(ctx, &list, client.InNamespace(eb.Namespace)); err != nil {
			logger.Errorw("Failed to list Sensors for EventBus change", "namespace", eb.Namespace, "eventBus", eb.Name, zap.Error(err))
			return nil
		}
		var reqs []reconcile.Request
		for _, s := range list.Items {
			if eventBusNameOrDefault(s.Spec.EventBusName) == eb.Name {
				reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: s.Namespace, Name: s.Name}})
			}
		}
		return reqs
	}
}
