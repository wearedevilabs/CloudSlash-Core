package telemetry

import (
	"context"
	"testing"
)

func TestInitMergesResourceSchemas(t *testing.T) {
	ctx := context.Background()
	shutdown, err := Init(ctx, "cloudslash-test", "1.0.0", "")
	if err != nil {
		t.Fatalf("initialize telemetry: %v", err)
	}
	t.Cleanup(func() {
		if err := shutdown(ctx); err != nil {
			t.Errorf("shutdown telemetry: %v", err)
		}
	})
}
