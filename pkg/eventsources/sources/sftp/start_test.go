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

package sftp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestParsePollIntervalDuration(t *testing.T) {
	d, err := parsePollIntervalDuration("30s")
	assert.NoError(t, err)
	assert.Equal(t, 30*time.Second, d)

	d, err = parsePollIntervalDuration("")
	assert.NoError(t, err)
	assert.Equal(t, defaultPollIntervalDuration, d)

	d, err = parsePollIntervalDuration("abc")
	assert.Error(t, err)
	assert.Equal(t, defaultPollIntervalDuration, d)
}
