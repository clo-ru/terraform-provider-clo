package clo

import (
	"context"
	"fmt"

	"github.com/clo-ru/terraform-provider-clo/v2/internal/cloapi"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func dataSourceProject() *schema.Resource {
	return &schema.Resource{
		Description: "Fetches a single project by `id` or by `display_name`. Deleted projects are never matched.",
		ReadContext: dataSourceProjectRead,
		Schema: map[string]*schema.Schema{
			"id": {
				Description:  "ID of the project",
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"id", "display_name"},
			},
			"display_name": {
				Description:  "Project name shown in the control panel",
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"id", "display_name"},
			},
			"description": {
				Description: "Project description",
				Type:        schema.TypeString, Computed: true},
			"name": {
				Description: "System name of the project, assigned by the API",
				Type:        schema.TypeString, Computed: true},
			"status": {
				Description: "Current lifecycle status of the project",
				Type:        schema.TypeString, Computed: true},
			"switch_status": {
				Description: "Power switch position reported by the API (`ON`/`OFF`)",
				Type:        schema.TypeString, Computed: true},
			"created_in": {
				Description: "Timestamp the project was created",
				Type:        schema.TypeString, Computed: true},
			"stopping_reason": {
				Description: "Why the project was stopped, if it is",
				Type:        schema.TypeString, Computed: true},
			"has_abuse": {
				Description: "Whether the project has open abuse issues",
				Type:        schema.TypeBool, Computed: true},
		},
	}
}

func dataSourceProjectRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3

	var p *cloapi.Project
	if id, ok := d.GetOk("id"); ok {
		got, err := cli.GetProject(ctx, id.(string))
		if err != nil {
			return diag.FromErr(err)
		}
		p = got
	} else {
		projects, err := cli.ListProjects(ctx)
		if err != nil {
			return diag.FromErr(err)
		}
		found, err := findProjectByDisplayName(projects, d.Get("display_name").(string))
		if err != nil {
			return diag.FromErr(err)
		}
		p = found
	}

	d.SetId(p.ID)
	fields := map[string]interface{}{
		"display_name":    p.DisplayName,
		"description":     p.Description,
		"name":            p.Name,
		"status":          p.Status,
		"switch_status":   p.SwitchStatus,
		"created_in":      p.CreatedIn,
		"stopping_reason": p.StoppingReason,
		"has_abuse":       p.HasAbuse,
	}
	for k, val := range fields {
		if e := d.Set(k, val); e != nil {
			return diag.FromErr(e)
		}
	}
	return nil
}

// findProjectByDisplayName returns the one live project with that name. The
// API's list includes deleted projects, whose names may have been reused.
func findProjectByDisplayName(projects []cloapi.Project, name string) (*cloapi.Project, error) {
	var match *cloapi.Project
	for i := range projects {
		p := &projects[i]
		if p.DisplayName != name || p.Status == deletedProject {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("more than one project is named %q; look it up by id instead", name)
		}
		match = p
	}
	if match == nil {
		return nil, fmt.Errorf("no project named %q", name)
	}
	return match, nil
}
