// SPDX-License-Identifier: AGPL-3.0-or-later
package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// ParseInformationalProfile is the shared boundary for locally authored and
// plugin-supplied informational policies. It validates rule semantics and does
// not admit executable actions merely because a publisher supplied them.
func ParseInformationalProfile(raw []byte) (Profile, error) {
	if len(raw) > manifest.MaxPolicyProfileBytes {
		return Profile{}, errors.New("profile exceeds 1 MiB")
	}
	var profile Profile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(&profile); err != nil {
		return Profile{}, fmt.Errorf("decode profile: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Profile{}, errors.New("profile must contain exactly one JSON object")
	}
	for _, rule := range profile.Rules {
		if rule.Action != nil {
			return Profile{}, fmt.Errorf("profile rule %q contains an action; informational profiles cannot authorize actions", rule.ID)
		}
	}
	canonical, _, err := canonicalProfile(profile)
	return canonical, err
}
