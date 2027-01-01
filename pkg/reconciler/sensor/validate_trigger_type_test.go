/*
Copyright 2018 The Argoproj Authors.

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
	"github.com/stretchr/testify/assert"
)

func TestValidateTriggerTemplateExactlyOneType(t *testing.T) {
	httpTrigger := &v1alpha1.HTTPTrigger{URL: "https://example.com"}
	kafkaTrigger := &v1alpha1.KafkaTrigger{
		URL:     "kafka.example.com:9092",
		Topic:   "events",
		Payload: []v1alpha1.TriggerParameter{},
	}
	emailTrigger := &v1alpha1.EmailTrigger{Host: "smtp.example.com", Port: 587}

	tests := []struct {
		name     string
		template *v1alpha1.TriggerTemplate
		wantErr  string
	}{
		{
			name: "single trigger type",
			template: &v1alpha1.TriggerTemplate{
				Name: "single",
				HTTP: httpTrigger,
			},
		},
		{
			name: "no trigger type",
			template: &v1alpha1.TriggerTemplate{
				Name: "none",
			},
			wantErr: "trigger template none must specify exactly one trigger type, got 0",
		},
		{
			name: "two trigger types",
			template: &v1alpha1.TriggerTemplate{
				Name:  "two",
				HTTP:  httpTrigger,
				Kafka: kafkaTrigger,
			},
			wantErr: "trigger template two must specify exactly one trigger type, got 2",
		},
		{
			name: "three trigger types",
			template: &v1alpha1.TriggerTemplate{
				Name:  "three",
				HTTP:  httpTrigger,
				Kafka: kafkaTrigger,
				Email: emailTrigger,
			},
			wantErr: "trigger template three must specify exactly one trigger type, got 3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTriggerTemplate(tt.template)
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.wantErr)
			}
		})
	}
}
