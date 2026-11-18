package main

import (
	"log"

	bm "github.com/DrSkyle/cloudslash/v2/pkg/engine/benchmark"
)

func main() {
	log.Println("CloudSlash Benchmark System")
	log.Println("===========================")
	log.Println()
	log.Println("This is a demonstration of the benchmark system.")
	log.Println("For actual benchmark execution, use the CLI:")
	log.Println()
	log.Println("  cloudslash benchmark run [options]")
	log.Println("  cloudslash benchmark compare")
	log.Println("  cloudslash benchmark history")
	log.Println()

	// Example usage
	log.Println("Example usage:")
	log.Println()

	// Create a benchmark tracker
	tracker := bm.NewBenchmarkTracker(".benchmark-results/baselines", ".benchmark-results")

	// List baselines (if any)
	baselines, err := tracker.GetRecentResults(5)
	if err != nil {
		log.Printf("No baselines found: %v", err)
	} else {
		if len(baselines) > 0 {
			log.Printf("Found %d recent benchmark runs:\n", len(baselines))
			for _, baseline := range baselines {
				log.Printf("  - %s: %s (resources: %d)\n",
					baseline.Timestamp.UTC().Format("2006-01-02 15:04:05"),
					baseline.Commit[:12],
					baseline.Resources)
			}
		} else {
			log.Println("No baselines available. Run benchmarks to create one.")
		}
	}

	log.Println()
	log.Println("✓ Benchmark system is ready to use")
}
