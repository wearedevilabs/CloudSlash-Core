// cloudslash-policy-author exposes shared core package authoring over JSON.
// It never executes submitted source or performs installation or publication.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/DrSkyle/cloudslash/v2/pkg/pluginpackage"
	"io"
	"os"
)

type request struct {
	Operation  string                    `json:"operation"`
	Name       string                    `json:"name"`
	Repository string                    `json:"repository"`
	Draft      pluginpackage.PolicyDraft `json:"draft"`
	Files      map[string]string         `json:"files,omitempty"`
}

func run(ctx context.Context, in io.Reader, out io.Writer) error {
	raw, err := io.ReadAll(io.LimitReader(in, (512<<10)+1))
	if err != nil || len(raw) > 512<<10 {
		return errors.New("author input too large")
	}
	var r request
	// All adapter fields are closed; draft/profile validation belongs to core.
	if err := strictJSON(raw, &r); err != nil {
		return err
	}
	switch r.Operation {
	case "source.project":
		files, err := pluginpackage.SourceProject(ctx, pluginpackage.SourceOptions{Name: r.Name, Repository: r.Repository, SDKPath: os.Getenv("CLOUDSLASH_AUTHOR_SDK_PATH")}, r.Files)
		if err != nil {
			return err
		}
		text := map[string]string{}
		for name, data := range files {
			text[name] = string(data)
		}
		return json.NewEncoder(out).Encode(map[string]any{"files": text})

	case "template":
		draft, err := pluginpackage.NewPolicyDraft(r.Name, r.Repository)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"draft": draft})
	case "validate":
		files, err := pluginpackage.ExportPolicyDraft(ctx, r.Name, r.Repository, r.Draft)
		if err != nil {
			return err
		}
		text := make(map[string]string, len(files))
		for name, data := range files {
			text[name] = string(data)
		}
		return json.NewEncoder(out).Encode(map[string]any{"draft": r.Draft, "files": text})
	default:
		return errors.New("unsupported author operation")
	}
}
func main() {
	if err := run(context.Background(), os.Stdin, os.Stdout); err != nil {
		// Return bounded diagnostics only to the requesting author, never service logs.
		detail := err.Error()
		if len(detail) > 512 {
			detail = detail[:512]
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": detail})
		_, _ = os.Stderr.WriteString("policy draft failed core validation\n")
		os.Exit(1)
	}
}

func strictJSON(raw []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON object")
	}
	return nil
}
