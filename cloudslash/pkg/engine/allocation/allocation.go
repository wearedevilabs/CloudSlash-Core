// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package allocation attributes cloud spend to organizational units (teams)
// using an optional org-map, and produces chargeback/leaderboard views for
// Finance. It is intentionally self-contained: the only output format that
// needs care (XLSX) is generated with the standard library.
package allocation

import (
	"archive/zip"
	"bytes"
	"fmt"
	"html"
	"os"
	"sort"
	"strconv"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"gopkg.in/yaml.v3"
)

// OrgMap maps an owner identity (email or tag value) to a team name. A nil or
// empty OrgMap leaves every resource unattributed.
type OrgMap map[string]string

// LoadOrgMap reads an org-map.yaml and inverts it into an owner→team lookup.
// The file format maps team names to a list of owner identifiers:
//
//	platform:
//	  - platform@company.com
//	  - devops@company.com
//	data:
//	  - data@company.com
//
// A missing file returns a nil map with no error, so attribution is optional.
func LoadOrgMap(path string) (OrgMap, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var raw map[string][]string
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	m := make(OrgMap, len(raw))
	for team, owners := range raw {
		for _, owner := range owners {
			m[owner] = team
		}
	}
	return m, nil
}

// Resource is a single attributed resource in a chargeback report.
type Resource struct {
	CRN        string  `json:"crn"`
	Owner      string  `json:"owner,omitempty"`
	MonthlyUSD float64 `json:"monthly_usd"`
	IsWaste    bool    `json:"is_waste"`
}

// OrgUnit aggregates spend for one team.
type OrgUnit struct {
	Team       string     `json:"team"`
	Resources  []Resource `json:"resources"`
	TotalSpend float64    `json:"total_spend"`
	TotalWaste float64    `json:"total_waste"`
}

// Unattributed holds resources with no known owner.
type Unattributed struct {
	Resources []Resource `json:"resources"`
}

// ChargebackReport is the Finance-facing per-team spend breakdown for a
// billing period.
type ChargebackReport struct {
	Period       string       `json:"period"`
	TotalSpend   float64      `json:"total_spend"`
	TotalWaste   float64      `json:"total_waste"`
	OrgUnits     []OrgUnit    `json:"org_units"`
	Unattributed Unattributed `json:"unattributed"`
}

// BuildChargebackReport aggregates the graph's monthly spend by team using the
// provided org map. Resources without a mapped owner land in Unattributed.
func BuildChargebackReport(g *graph.Graph, orgMap OrgMap, period string) *ChargebackReport {
	report := &ChargebackReport{Period: period}
	units := make(map[string]*OrgUnit)

	for n := range g.GetNodes() {
		owner := resolveOwner(n)
		resource := Resource{
			CRN:        n.IDStr(),
			Owner:      owner,
			MonthlyUSD: n.Cost,
			IsWaste:    n.IsWaste && !n.Ignored,
		}

		report.TotalSpend += n.Cost
		if resource.IsWaste {
			report.TotalWaste += n.Cost
		}

		team := orgMap[owner]
		if team == "" {
			report.Unattributed.Resources = append(report.Unattributed.Resources, resource)
			continue
		}

		unit, ok := units[team]
		if !ok {
			unit = &OrgUnit{Team: team}
			units[team] = unit
		}
		unit.Resources = append(unit.Resources, resource)
		unit.TotalSpend += n.Cost
		if resource.IsWaste {
			unit.TotalWaste += n.Cost
		}
	}

	for _, unit := range units {
		report.OrgUnits = append(report.OrgUnits, *unit)
	}
	sort.Slice(report.OrgUnits, func(i, j int) bool {
		return report.OrgUnits[i].TotalSpend > report.OrgUnits[j].TotalSpend
	})
	return report
}

// resolveOwner returns a node's owner identity, preferring the "Owner"
// property and falling back to common tag keys.
func resolveOwner(n *graph.Node) string {
	if v, ok := n.Properties["Owner"].(string); ok && v != "" {
		return v
	}
	tags, ok := n.Properties["tags"].(map[string]string)
	if !ok {
		return ""
	}
	for _, key := range []string{"owner", "team", "email"} {
		if v := tags[key]; v != "" {
			return v
		}
	}
	return ""
}

// ToXLSX renders the report as a three-sheet Excel workbook
// (Executive Summary, Resource Detail, Unattributed).
func (r *ChargebackReport) ToXLSX() ([]byte, error) {
	summary := [][]string{{"Team", "Total Spend (USD/mo)", "Waste (USD/mo)", "Resources"}}
	for _, u := range r.OrgUnits {
		summary = append(summary, []string{
			u.Team,
			strconv.FormatFloat(u.TotalSpend, 'f', 2, 64),
			strconv.FormatFloat(u.TotalWaste, 'f', 2, 64),
			strconv.Itoa(len(u.Resources)),
		})
	}

	detail := [][]string{{"CRN", "Team", "Owner", "Monthly USD", "Waste"}}
	for _, u := range r.OrgUnits {
		for _, res := range u.Resources {
			detail = append(detail, []string{res.CRN, u.Team, res.Owner, fmt.Sprintf("%.2f", res.MonthlyUSD), strconv.FormatBool(res.IsWaste)})
		}
	}

	unattributed := [][]string{{"CRN", "Owner", "Monthly USD", "Waste"}}
	for _, res := range r.Unattributed.Resources {
		unattributed = append(unattributed, []string{res.CRN, res.Owner, fmt.Sprintf("%.2f", res.MonthlyUSD), strconv.FormatBool(res.IsWaste)})
	}

	return buildXLSX([]xlsxSheet{
		{name: "Executive Summary", rows: summary},
		{name: "Resource Detail", rows: detail},
		{name: "Unattributed", rows: unattributed},
	})
}

// Leaderboard is a ranked summary of team spend/waste.
type Leaderboard struct {
	Teams []LeaderboardRow `json:"teams"`
}

// LeaderboardRow is one team's ranked position.
type LeaderboardRow struct {
	Team  string  `json:"team"`
	Spend float64 `json:"spend"`
	Waste float64 `json:"waste"`
}

// BuildLeaderboard converts a chargeback report into a spend-ranked team
// leaderboard. If topN is non-nil, only the top N teams are retained.
func BuildLeaderboard(cb *ChargebackReport, topN *int) Leaderboard {
	rows := make([]LeaderboardRow, 0, len(cb.OrgUnits))
	for _, u := range cb.OrgUnits {
		rows = append(rows, LeaderboardRow{Team: u.Team, Spend: u.TotalSpend, Waste: u.TotalWaste})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Waste > rows[j].Waste })

	if topN != nil && *topN >= 0 && len(rows) > *topN {
		rows = rows[:*topN]
	}
	return Leaderboard{Teams: rows}
}

// Allocate groups monthly spend by an arbitrary tag value on each node,
// returning tag value → total monthly cost. Used by the daemon's
// /api/v1/allocation endpoint.
func Allocate(g *graph.Graph, tagKey string) map[string]float64 {
	result := make(map[string]float64)
	for n := range g.GetNodes() {
		tags, ok := n.Properties["tags"].(map[string]string)
		if !ok {
			continue
		}
		value := tags[tagKey]
		if value == "" {
			value = "(untagged)"
		}
		result[value] += n.Cost
	}
	return result
}

// xlsxSheet is a named grid of string cells for XLSX generation.
type xlsxSheet struct {
	name string
	rows [][]string
}

// buildXLSX produces a minimal but valid XLSX workbook using inline strings.
func buildXLSX(sheets []xlsxSheet) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	// [Content_Types].xml
	ct := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
`
	for i := range sheets {
		ct += fmt.Sprintf(`<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`+"\n", i+1)
	}
	ct += `</Types>`

	// _rels/.rels
	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

	// xl/workbook.xml
	wb := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`
	wbRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	for i, s := range sheets {
		wb += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, html.EscapeString(s.name), i+1, i+1)
		wbRels += fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
	}
	wb += `</sheets></workbook>`
	wbRels += `</Relationships>`

	files := map[string]string{
		"[Content_Types].xml":        ct,
		"_rels/.rels":                rels,
		"xl/workbook.xml":            wb,
		"xl/_rels/workbook.xml.rels": wbRels,
	}
	for i, s := range sheets {
		files[fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)] = renderSheet(s.rows)
	}

	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderSheet(rows [][]string) string {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for _, row := range rows {
		b.WriteString(`<row>`)
		for _, cell := range row {
			b.WriteString(`<c t="inlineStr"><is><t>`)
			b.WriteString(html.EscapeString(cell))
			b.WriteString(`</t></is></c>`)
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}
