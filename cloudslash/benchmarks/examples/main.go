package main

import (
	"fmt"
	"log"

	bm "github.com/DrSkyle/cloudslash/v2/pkg/engine/benchmark"
)

func main() {
	fmt.Println("CloudSlash Benchmark System")
	fmt.Println("===========================")
	fmt.Println()
	fmt.Println("This is a demonstration of the benchmark system.")
	fmt.Println("For actual benchmark execution, use the CLI:")
	fmt.Println()
	fmt.Println("  cloudslash benchmark run [options]")
	fmt.Println("  cloudslash benchmark compare")
	fmt.Println("  cloudslash benchmark history")
	fmt.Println()

	// Example usage
	fmt.Println("Example usage:")
	fmt.Println()

	// Create a benchmark tracker
	tracker := bm.NewBenchmarkTracker(".benchmark-results/baselines", ".benchmark-results")

	// List baselines (if any)
	baselines, err := tracker.GetRecentResults(5)
	if err != nil {
		log.Printf("No baselines found: %v", err)
	} else {
		if len(baselines) > 0 {
			fmt.Printf("Found %d recent benchmark runs:\n", len(baselines))
			for _, baseline := range baselines {
				fmt.Printf("  - %s: %s (resources: %d)\n",
					baseline.Timestamp.UTC().Format("2006-01-02 15:04:05"),
					baseline.Commit[:12],
					baseline.Resources)
			}
		} else {
			fmt.Println("No baselines available. Run benchmarks to create one.")
		}
	}

	fmt.Println()
	fmt.Println("✓ Benchmark system is ready to use")
}
