// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package tetris

// Dimensions defines multi-dimensional compute, storage, and network resources.
// CPU in millicores, RAM in MiB, IOPS in ops/sec, NetBw in Mbps, GPU in units.
type Dimensions struct {
	CPU   float64
	RAM   float64
	IOPS  float64
	NetBw float64
	GPU   float64
}

// Item represents a deployable workload vector.
type Item struct {
	ID         string
	Dimensions Dimensions
	Group      string
}

// Bin represents a multi-dimensional resource container.
type Bin struct {
	ID       string
	Capacity Dimensions
	Items    []*Item
	Used     Dimensions
}

// AddItem places an item inside the bin if all constrained dimensions fit.
func (b *Bin) AddItem(item *Item) bool {
	if !b.CanFit(item) {
		return false
	}

	b.Items = append(b.Items, item)
	b.Used.CPU += item.Dimensions.CPU
	b.Used.RAM += item.Dimensions.RAM
	b.Used.IOPS += item.Dimensions.IOPS
	b.Used.NetBw += item.Dimensions.NetBw
	b.Used.GPU += item.Dimensions.GPU
	return true
}

// CanFit checks whether item fits within the residual capacity across all active dimensions.
func (b *Bin) CanFit(item *Item) bool {
	if b.Capacity.CPU > 0 && b.Used.CPU+item.Dimensions.CPU > b.Capacity.CPU {
		return false
	}
	if b.Capacity.RAM > 0 && b.Used.RAM+item.Dimensions.RAM > b.Capacity.RAM {
		return false
	}
	if b.Capacity.IOPS > 0 && b.Used.IOPS+item.Dimensions.IOPS > b.Capacity.IOPS {
		return false
	}
	if b.Capacity.NetBw > 0 && b.Used.NetBw+item.Dimensions.NetBw > b.Capacity.NetBw {
		return false
	}
	if b.Capacity.GPU > 0 && b.Used.GPU+item.Dimensions.GPU > b.Capacity.GPU {
		return false
	}
	return true
}

// Waste calculates unused capacity across all dimensions.
func (b *Bin) Waste() Dimensions {
	return Dimensions{
		CPU:   b.Capacity.CPU - b.Used.CPU,
		RAM:   b.Capacity.RAM - b.Used.RAM,
		IOPS:  b.Capacity.IOPS - b.Used.IOPS,
		NetBw: b.Capacity.NetBw - b.Used.NetBw,
		GPU:   b.Capacity.GPU - b.Used.GPU,
	}
}

// Efficiency calculates average utilization across active capacity dimensions.
func (b *Bin) Efficiency() float64 {
	var sum float64
	var dims int
	if b.Capacity.CPU > 0 {
		sum += b.Used.CPU / b.Capacity.CPU
		dims++
	}
	if b.Capacity.RAM > 0 {
		sum += b.Used.RAM / b.Capacity.RAM
		dims++
	}
	if b.Capacity.IOPS > 0 {
		sum += b.Used.IOPS / b.Capacity.IOPS
		dims++
	}
	if b.Capacity.NetBw > 0 {
		sum += b.Used.NetBw / b.Capacity.NetBw
		dims++
	}
	if b.Capacity.GPU > 0 {
		sum += b.Used.GPU / b.Capacity.GPU
		dims++
	}
	if dims == 0 {
		return 0
	}
	return sum / float64(dims)
}
