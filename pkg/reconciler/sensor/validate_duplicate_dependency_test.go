/*
Copyright 2027 The Argoproj Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package sensor

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

func TestValidateDependenciesRejectsDuplicateNames(t *testing.T) {
	dependencies := []v1alpha1.EventDependency{
		{Name: "dep-01", EventSourceName: "source-01", EventName: "event-01"},
		{Name: "dep-01", EventSourceName: "source-02", EventName: "event-02"},
	}

	err := validateDependencies(dependencies, &v1alpha1.EventBus{})
	assert.EqualError(t, err, "duplicate dependency name: dep-01")
}
