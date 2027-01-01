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

	"github.com/argoproj/argo-events/pkg/apis/events/v1alpha1"
)

func TestValidateTriggerRateLimit(t *testing.T) {
	tests := []struct {
		name      string
		rateLimit *v1alpha1.RateLimit
	}{
		{name: "zero requests", rateLimit: &v1alpha1.RateLimit{RequestsPerUnit: 0, Unit: v1alpha1.Second}},
		{name: "negative requests", rateLimit: &v1alpha1.RateLimit{RequestsPerUnit: -1, Unit: v1alpha1.Minute}},
		{name: "unknown unit", rateLimit: &v1alpha1.RateLimit{RequestsPerUnit: 10, Unit: v1alpha1.RateLimiteUnit("Day")}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			trigger := v1alpha1.Trigger{
				Template:  &v1alpha1.TriggerTemplate{Name: "test"},
				RateLimit: test.rateLimit,
			}
			if err := validateTrigger(trigger); err == nil {
				t.Fatalf("validateTrigger() returned no error for rateLimit %+v", test.rateLimit)
			}
		})
	}
}
