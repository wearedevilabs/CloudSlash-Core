// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tetris

import (
	"fmt"
	"math"
	"testing"
)

func TestPacker_Tetris(t *testing.T) {
	// Standard AWS EC2 Sizes (ish)
	// m5.large: 2 vCPU, 8 GiB RAM
	binFactory := func() *Bin {
		return &Bin{
			Capacity: Dimensions{CPU: 2000, RAM: 8192},
		}
	}

	items := []*Item{
		{ID: "pod-1", Dimensions: Dimensions{CPU: 950, RAM: 3900}},
		{ID: "pod-2", Dimensions: Dimensions{CPU: 950, RAM: 3900}},
		{ID: "pod-3", Dimensions: Dimensions{CPU: 950, RAM: 3900}},
		{ID: "pod-4", Dimensions: Dimensions{CPU: 950, RAM: 3900}},
		// B: Small fragmentation fillers
		{ID: "sidecar-1", Dimensions: Dimensions{CPU: 100, RAM: 100}},
		{ID: "sidecar-2", Dimensions: Dimensions{CPU: 100, RAM: 100}},
	}

	packer := NewPacker()
	bins := packer.Pack(items, binFactory)

	fmt.Printf("\n🧩 Tetris Packing Result: %d Bins Used\n", len(bins))
	for i, b := range bins {
		fmt.Printf(" [ Bin %d ] Efficiency: %.1f%%\n", i+1, b.Efficiency()*100)
		for _, item := range b.Items {
			fmt.Printf("   ├─ %s (%.0f mCPU / %.0f MiB)\n", item.ID, item.Dimensions.CPU, item.Dimensions.RAM)
		}
		waste := b.Waste()
		fmt.Printf("   └─ Waste: %.0f mCPU / %.0f MiB\n", waste.CPU, waste.RAM)
	}

	if len(bins) > 2 {
		t.Errorf("Inefficient Packing! Used %d bins, expected 2.", len(bins))
	}
}

func TestPacker_CosineComplementarityMultiDim(t *testing.T) {
	// Node capacity: 4000 mCPU, 16384 MiB RAM, 10000 IOPS, 5000 Mbps NetBw
	binFactory := func() *Bin {
		return &Bin{
			Capacity: Dimensions{CPU: 4000, RAM: 16384, IOPS: 10000, NetBw: 5000},
		}
	}

	// Complementary workloads:
	// - 2 CPU/Network heavy workloads (3000 CPU, 2048 RAM, 1000 IOPS, 4000 NetBw)
	// - 2 RAM/IOPS heavy workloads (1000 CPU, 14336 RAM, 9000 IOPS, 1000 NetBw)
	// Each complementary pair sums to 100% of every dimension (4000 CPU, 16384 RAM, 10000 IOPS, 5000 NetBw)
	// and should pack into exactly 2 bins with 100% multi-dimensional efficiency.
	items := []*Item{
		{ID: "cpu-net-1", Dimensions: Dimensions{CPU: 3000, RAM: 2048, IOPS: 1000, NetBw: 4000}},
		{ID: "cpu-net-2", Dimensions: Dimensions{CPU: 3000, RAM: 2048, IOPS: 1000, NetBw: 4000}},
		{ID: "ram-iops-1", Dimensions: Dimensions{CPU: 1000, RAM: 14336, IOPS: 9000, NetBw: 1000}},
		{ID: "ram-iops-2", Dimensions: Dimensions{CPU: 1000, RAM: 14336, IOPS: 9000, NetBw: 1000}},
	}

	packer := NewPacker()
	bins := packer.Pack(items, binFactory)

	if len(bins) != 2 {
		t.Fatalf("expected 2 perfectly packed bins via cosine complementarity, got %d", len(bins))
	}
	for i, b := range bins {
		if math.Abs(b.Efficiency()-1.0) > 1e-6 {
			t.Errorf("bin %d expected 100%% efficiency, got %.2f%%", i, b.Efficiency()*100)
		}
	}
}
