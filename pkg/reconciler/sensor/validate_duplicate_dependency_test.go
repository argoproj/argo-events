package sensor

import (
	"testing"

	"github.com/stretchr/testify/assert"

	v1alpha1 "github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

func TestValidateDuplicateDependencyName(t *testing.T) {
	dep := v1alpha1.EventDependency{Name: "dep", EventSourceName: "es", EventName: "ev"}
	sensor := &v1alpha1.Sensor{Spec: v1alpha1.SensorSpec{Dependencies: []v1alpha1.EventDependency{dep, dep}}}
	assert.ErrorContains(t, validateDependencies(sensor), "duplicate dependency name")
}
