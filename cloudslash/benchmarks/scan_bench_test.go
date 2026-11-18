// These benchmarks measure scan performance with realistic resource counts.
// Run with: go test -bench=. ./benchmarks/... -benchmem
package benchmarks

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/mock"
)

// BenchmarkScan10k measures scan performance with 10k resources.
// This is the "fast mode" for CI feedback.
func BenchmarkScan10k(b *testing.B) {
	provider := mock.NewProvider(mock.WithResourceCount(10_000))

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		ctx := context.Background()
		client, err := provider.Scan(ctx, nil)
		if err != nil {
			b.Fatal(err)
		}

		// Drain the stream
		for {
			_, err := client.Recv()
			if err != nil {
				break
			}
		}
	}
}

// BenchmarkScan100k measures scan performance with 100k resources.
// This is the "standard" for >100k optimization target.
func BenchmarkScan100k(b *testing.B) {
	provider := mock.NewProvider(mock.WithResourceCount(100_000))

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		ctx := context.Background()
		client, err := provider.Scan(ctx, nil)
		if err != nil {
			b.Fatal(err)
		}

		for {
			_, err := client.Recv()
			if err != nil {
				break
			}
		}
	}
}

// BenchmarkScan1M measures scan performance with 1M resources.
// This tests scalability limits.
func BenchmarkScan1M(b *testing.B) {
	provider := mock.NewProvider(mock.WithResourceCount(1_000_000))

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		ctx := context.Background()
		client, err := provider.Scan(ctx, nil)
		if err != nil {
			b.Fatal(err)
		}

		for {
			_, err := client.Recv()
			if err != nil {
				break
			}
		}
	}
}

// BenchmarkMemoryProfile measures memory usage during scan.
func BenchmarkMemoryProfile(b *testing.B) {
	provider := mock.NewProvider(mock.WithResourceCount(100_000))

	// Force GC before measurement
	runtime.GC()

	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		ctx := context.Background()
		client, err := provider.Scan(ctx, nil)
		if err != nil {
			b.Fatal(err)
		}

		for {
			_, err := client.Recv()
			if err != nil {
				break
			}
		}
	}

	runtime.ReadMemStats(&m2)

	// Report peak memory
	alloc := m2.TotalAlloc - m1.TotalAlloc
	b.ReportMetric(float64(alloc)/1024/1024, "MB/op")
}

// BenchmarkStreamingLatency measures time-to-first-resource.
func BenchmarkStreamingLatency(b *testing.B) {
	provider := mock.NewProvider(
		mock.WithResourceCount(100_000),
		mock.WithLatency(50*time.Millisecond),
	)

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		start := time.Now()

		ctx := context.Background()
		client, err := provider.Scan(ctx, nil)
		if err != nil {
			b.Fatal(err)
		}

		// Time to first resource
		_, err = client.Recv()
		if err != nil {
			b.Fatal(err)
		}

		latency := time.Since(start)
		b.ReportMetric(float64(latency.Milliseconds()), "ms/to-first")

		// Drain remaining
		for {
			_, err := client.Recv()
			if err != nil {
				break
			}
		}
	}
}

// BenchmarkThroughput measures resources per second.
func BenchmarkThroughput(b *testing.B) {
	resourceCount := 100_000
	provider := mock.NewProvider(mock.WithResourceCount(resourceCount))

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		start := time.Now()

		ctx := context.Background()
		client, err := provider.Scan(ctx, nil)
		if err != nil {
			b.Fatal(err)
		}

		count := 0
		for {
			_, err := client.Recv()
			if err != nil {
				break
			}
			count++
		}

		duration := time.Since(start)
		throughput := float64(count) / duration.Seconds()
		b.ReportMetric(throughput, "resources/sec")
	}
}
