package sensor

import (
	"testing"

	"github.com/stretchr/testify/assert"

	v1alpha1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

func TestValidateDuplicateDependencyName(t *testing.T) {
	dep := v1alpha1.EventDependency{Name: "dep", EventSourceName: "es", EventName: "ev"}
	_ = dep
	assert.ErrorContains(t, validateDependencies([]v1alpha1.EventDependency{dep, dep}, &v1alpha1.EventBus{}), "duplicate dependency name")
}
