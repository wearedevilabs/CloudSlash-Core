// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package carbon implements Software Carbon Intensity (SCI) modeling
// in compliance with ISO/IEC 21031:2024 and Green Software Foundation standards.
package carbon

import (
	"strings"
)

// Regional grid carbon intensity in gCO2eq/kWh.
var regionalCarbonIntensity = map[string]float64{
	// North America
	"us-west-2":    95.0,  // Oregon (hydro-rich)
	"us-west-1":    210.0, // N. California
	"us-east-1":    360.0, // Virginia (PJM grid)
	"us-east-2":    420.0, // Ohio
	"ca-central-1": 120.0, // Montreal (hydro)

	// Europe
	"eu-north-1":   25.0,  // Stockholm (nuclear/hydro)
	"eu-west-1":    280.0, // Ireland
	"eu-west-2":    220.0, // London
	"eu-central-1": 320.0, // Frankfurt
	"eu-west-3":    60.0,  // Paris (nuclear)

	// Asia-Pacific
	"ap-south-1":     650.0, // Mumbai (coal heavy)
	"ap-southeast-1": 410.0, // Singapore
	"ap-northeast-1": 460.0, // Tokyo
	"ap-southeast-2": 520.0, // Sydney

	// Default baseline for unlisted or on-prem locations
	"default": 390.0,
}

const (
	// Average hardware power consumption constants (Green Software Foundation baselines)
	WattsPerVCPU       = 3.0   // 3 Watts per vCPU average under standard load
	WattsPerGBRAM      = 0.38  // 0.38 Watts per GiB memory
	KWhPerGBStorageMo  = 0.0012 // kWh per GB of SSD storage per month
	DataCenterPUE      = 1.15  // Power Usage Effectiveness multiplier
	HoursPerMonth      = 730.0
	MonthsPerYear      = 12.0
)

// GridCarbonIntensity returns the gCO2eq/kWh for a given cloud/on-prem region identifier.
func GridCarbonIntensity(region string) float64 {
	regionLower := strings.ToLower(strings.TrimSpace(region))
	if intensity, exists := regionalCarbonIntensity[regionLower]; exists {
		return intensity
	}
	// Prefix checks for sub-zones (e.g. us-east-1a -> us-east-1)
	for k, v := range regionalCarbonIntensity {
		if strings.HasPrefix(regionLower, k) {
			return v
		}
	}
	return regionalCarbonIntensity["default"]
}

// EstimateComputeCarbon calculates monthly energy consumption (kWh) and annual carbon emissions (kgCO2e/year).
func EstimateComputeCarbon(region string, vcpu int, ramGB float64, storageGB float64) (monthlyKWh float64, annualKgCO2e float64) {
	if vcpu < 1 {
		vcpu = 1
	}
	if ramGB < 0.5 {
		ramGB = 1.0
	}

	computeWatts := (float64(vcpu) * WattsPerVCPU) + (ramGB * WattsPerGBRAM)
	computeKWhMonthly := (computeWatts * HoursPerMonth / 1000.0) * DataCenterPUE
	storageKWhMonthly := (storageGB * KWhPerGBStorageMo) * DataCenterPUE

	monthlyKWh = computeKWhMonthly + storageKWhMonthly
	annualKWh := monthlyKWh * MonthsPerYear

	// Grid intensity is in gCO2eq/kWh. Divide by 1000 to get kgCO2e.
	gridFactor := GridCarbonIntensity(region)
	annualKgCO2e = (annualKWh * gridFactor) / 1000.0
	return monthlyKWh, annualKgCO2e
}

// EstimateStorageCarbon calculates carbon impact of standalone storage (e.g., EBS volume, disk image).
func EstimateStorageCarbon(region string, sizeGB float64) (monthlyKWh float64, annualKgCO2e float64) {
	monthlyKWh = (sizeGB * KWhPerGBStorageMo) * DataCenterPUE
	annualKWh := monthlyKWh * MonthsPerYear
	gridFactor := GridCarbonIntensity(region)
	annualKgCO2e = (annualKWh * gridFactor) / 1000.0
	return monthlyKWh, annualKgCO2e
}
