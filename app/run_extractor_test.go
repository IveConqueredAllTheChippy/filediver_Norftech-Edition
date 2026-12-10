package app

import (
	"strings"
	"testing"

	"github.com/xypwn/filediver/extractor"
)

// One crashing extractor must come back as that file's error, not end the batch.
func TestRunExtractorRecoversPanic(t *testing.T) {
	err := runExtractor(func(*extractor.Context) error { panic("boom") }, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v", err)
	}
}
