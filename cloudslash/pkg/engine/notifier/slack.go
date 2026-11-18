// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package notifier

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// SlackSummary carries the cost summary forwarded to Slack notifications.
// Previously this used report.Summary from the now-deleted report package.
// The Daemon streams live data to the Web UI over WebSocket; this struct
// is only used for the optional headless Slack alert in CI mode.
type SlackSummary struct {
	Region       string
	TotalScanned int
	TotalWaste   int
	TotalSavings float64
}

// SlackClient handles Slack notifications.
type SlackClient struct {
	mu         sync.Mutex
	WebhookURL string
	Channel    string
}

// NewSlackClient initializes the Slack integration.
func NewSlackClient(webhookURL string, channel string) *SlackClient {
	return &SlackClient{WebhookURL: webhookURL, Channel: channel}
}

// UpdateWebhook hot-swaps the webhook URL and channel without restarting the daemon.
// Called by the config reload path when the operator changes Slack settings via the API or TUI.
func (s *SlackClient) UpdateWebhook(url, channel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.WebhookURL = url
	s.Channel = channel
}

// SendAnalysisReport sends a cost summary block to the configured Slack webhook.
func (s *SlackClient) SendAnalysisReport(summary SlackSummary) error {
	if s.WebhookURL == "" {
		return nil
	}
	return s.send(s.constructPayload(summary))
}

// SendMessage sends a plain-text message (used by mock/chaos mode).
func (s *SlackClient) SendMessage(text string) error {
	return s.send(map[string]interface{}{
		"text": text,
	})
}

func (s *SlackClient) constructPayload(summary SlackSummary) map[string]interface{} {
	statusIcon := "🟢"
	if summary.TotalSavings > 1000 {
		statusIcon = "🔴"
	} else if summary.TotalSavings > 0 {
		statusIcon = "🟡"
	}

	blocks := []map[string]interface{}{
		{
			"type": "header",
			"text": map[string]interface{}{
				"type": "plain_text",
				"text": fmt.Sprintf("%s Infrastructure Optimization Report", statusIcon),
			},
		},
		{
			"type": "context",
			"elements": []map[string]interface{}{
				{
					"type": "mrkdwn",
					"text": fmt.Sprintf("*Scan Date:* %s | *Region:* %s", time.Now().Format("2006-01-02"), summary.Region),
				},
			},
		},
		{"type": "divider"},
		{
			"type": "section",
			"fields": []map[string]interface{}{
				{"type": "mrkdwn", "text": fmt.Sprintf("*Total Potential Savings:*\n$%.2f/mo", summary.TotalSavings)},
				{"type": "mrkdwn", "text": fmt.Sprintf("*Resources Analyzed:*\n%d", summary.TotalScanned)},
				{"type": "mrkdwn", "text": fmt.Sprintf("*Inefficiencies Identified:*\n%d", summary.TotalWaste)},
			},
		},
	}

	if summary.TotalSavings > 500 {
		blocks = append(blocks, map[string]interface{}{
			"type": "section",
			"text": map[string]interface{}{
				"type": "mrkdwn",
				"text": "⚠️ *High Financial Impact Detected* — Significant unused infrastructure identified. S.A.U. quarantine recommended.",
			},
		})
	}

	payload := map[string]interface{}{"blocks": blocks}
	if s.Channel != "" {
		payload["channel"] = s.Channel
	}
	return payload
}

// SendBudgetAlert sends a cost velocity alert.
func (s *SlackClient) SendBudgetAlert(velocity float64, acceleration float64) error {
	return s.send(map[string]interface{}{
		"blocks": []map[string]interface{}{
			{
				"type": "header",
				"text": map[string]interface{}{"type": "plain_text", "text": "🔥 Cost Velocity Alert"},
			},
			{
				"type": "section",
				"text": map[string]interface{}{
					"type": "mrkdwn",
					"text": fmt.Sprintf("Spend is accelerating.\n*Velocity:* +$%.2f/mo per hour\n*Acceleration:* +%.2f%%", velocity, acceleration),
				},
			},
		},
	})
}

func (s *SlackClient) send(payload map[string]interface{}) error {
	s.mu.Lock()
	webhookURL := s.WebhookURL
	s.mu.Unlock()
	if webhookURL == "" {
		return nil
	}
	jsonPayload, _ := json.Marshal(payload)
	req, _ := http.NewRequest("POST", webhookURL, bytes.NewBuffer(jsonPayload))
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}
