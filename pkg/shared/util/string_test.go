package util

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRandomString(t *testing.T) {
	str := RandomString(20)
	assert.Equal(t, 20, len(str))
}

func TestConvertToDNSLabel(t *testing.T) {
	str := "_123Th-123__2343Test-"
	assert.Equal(t, "123th-123--2343test", ConvertToDNSLabel(str))

	// A truncation boundary that falls on an invalid character must not leave a trailing "-"
	str = strings.Repeat("a", 62) + ".b"
	assert.Equal(t, strings.Repeat("a", 62), ConvertToDNSLabel(str))
}
