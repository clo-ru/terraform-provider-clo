package cloapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	gen "github.com/clo-ru/cloapi-go-client/v3"
)

// Project is the provider-facing view of a project. Status is the lifecycle
// state (ACTIVE, STOPPED, DELETING, ...); SwitchStatus is the user's ON/OFF
// power switch toggled by Start/Stop.
type Project struct {
	ID             string
	Name           string
	DisplayName    string
	Description    string
	Status         string
	SwitchStatus   string
	CreatedIn      string
	StoppingReason string
	HasAbuse       bool
}

func projectFromSchema(p *gen.ProjectDetailSchema) Project {
	proj := Project{
		ID:           p.Id,
		Name:         p.Name,
		Status:       p.Status,
		SwitchStatus: p.SwitchStatus,
		CreatedIn:    p.Created.Format(time.RFC3339),
	}
	if p.DisplayName != nil {
		proj.DisplayName = *p.DisplayName
	}
	if p.Description != nil {
		proj.Description = *p.Description
	}
	if p.HasAbuse != nil {
		proj.HasAbuse = *p.HasAbuse
	}
	if p.StoppingReason != nil {
		proj.StoppingReason = *p.StoppingReason
	}
	return proj
}

// ListProjects returns the account's projects (single page, matching v2 behavior).
// The API includes deleted projects, with status DELETED.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	resp, err := c.gen.ProjectListWithResponse(ctx)
	if err != nil {
		return nil, err
	}
	if resp.OK == nil || resp.OK.Result == nil {
		return nil, nil
	}
	items := *resp.OK.Result
	out := make([]Project, 0, len(items))
	for i := range items {
		out = append(out, projectFromSchema(&items[i]))
	}
	return out, nil
}

// CreateProject creates a project and returns its ID. Limits can't be set here:
// the generated body has no way to carry them, so callers apply them afterwards
// with PatchProjectLimits (which is also what the API does internally).
func (c *Client) CreateProject(ctx context.Context, displayName, description string) (string, error) {
	body := gen.ProjectCreateJSONRequestBody{DisplayName: &displayName}
	if description != "" {
		body.Description = &description
	}
	resp, err := c.gen.ProjectCreateWithResponse(ctx, body)
	if err != nil {
		return "", err
	}
	if resp.OK == nil || resp.OK.Result == nil {
		return "", errors.New("cloapi: empty project create response")
	}
	return resp.OK.Result.Id, nil
}

// GetProject returns the project's current detail. Once deletion has finished
// the API returns 404.
func (c *Client) GetProject(ctx context.Context, id string) (*Project, error) {
	resp, err := c.gen.ProjectDetailWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}
	if resp.OK == nil || resp.OK.Result == nil {
		return nil, errors.New("cloapi: empty project detail response")
	}
	p := projectFromSchema(resp.OK.Result)
	return &p, nil
}

// UpdateProject changes the display name and/or description. A nil pointer
// leaves that field unchanged; the API can't clear a description.
func (c *Client) UpdateProject(ctx context.Context, id string, displayName, description *string) error {
	_, err := c.gen.ProjectPatchDisplayNameDescriptionWithResponse(ctx, id,
		gen.ProjectPatchDisplayNameDescriptionJSONRequestBody{DisplayName: displayName, Description: description})
	return err
}

// DeleteProject starts deleting the project and everything in it.
func (c *Client) DeleteProject(ctx context.Context, id string) error {
	_, err := c.gen.ProjectDeleteWithResponse(ctx, id)
	return err
}

// StartProject switches the project on.
func (c *Client) StartProject(ctx context.Context, id string) error {
	_, err := c.gen.ProjectStartWithResponse(ctx, id)
	return err
}

// StopProject switches the project off, stopping everything in it.
func (c *Client) StopProject(ctx context.Context, id string) error {
	_, err := c.gen.ProjectStopWithResponse(ctx, id)
	return err
}

// ProjectLimit is one per-project quota. Max is nil when the quota is disabled,
// meaning the project has no cap of its own and shares the account's limit.
type ProjectLimit struct {
	Name    string
	Max     *int
	Used    int
	Measure string
	Enabled bool
}

// GetProjectLimits returns the project's quotas.
func (c *Client) GetProjectLimits(ctx context.Context, id string) ([]ProjectLimit, error) {
	resp, err := c.gen.ProjectLimitsListWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}
	if resp.OK == nil || resp.OK.Result == nil {
		return nil, nil
	}
	out := make([]ProjectLimit, 0, len(*resp.OK.Result))
	for _, l := range *resp.OK.Result {
		pl := ProjectLimit{Name: l.Name, Max: l.Max, Enabled: l.Enabled}
		if l.Used != nil {
			pl.Used = *l.Used
		}
		if l.Measure != nil {
			pl.Measure = *l.Measure
		}
		out = append(out, pl)
	}
	return out, nil
}

// PatchProjectLimits sets the named quotas (API names, e.g. "disk-space"). A
// nil value removes the project's cap. The generated body omits nil fields, so
// it can't express removal; the request body is built here instead.
func (c *Client) PatchProjectLimits(ctx context.Context, id string, limits map[string]*int) error {
	if len(limits) == 0 {
		return nil
	}
	b, err := json.Marshal(limits)
	if err != nil {
		return err
	}
	rsp, err := c.gen.ProjectPatchLimitsWithBody(ctx, id, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	_, err = gen.ParseProjectPatchLimitsResponse(rsp)
	return err
}
