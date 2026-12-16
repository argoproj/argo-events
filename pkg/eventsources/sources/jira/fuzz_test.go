/*
Copyright 2026 The Argoproj Authors.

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

package jira

import (
	"testing"
)

func FuzzVerifySignature(f *testing.F) {
	f.Add("sha256=a4771c39fbe90f317c7824e83ddef3caae9cb3d976c214ace1f2937e133263c9", []byte("Hello World!"))
	f.Add("sha256=", []byte{})
	f.Add("=", []byte("{}"))
	f.Fuzz(func(t *testing.T, header string, payload []byte) {
		_ = verifySignature(header, payload, []byte(testSecret))
	})
}
