package clo

import (
	"context"
	"strconv"
	"time"

	"github.com/clo-ru/terraform-provider-clo/v2/internal/cloapi"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func dataSourceProjects() *schema.Resource {
	return &schema.Resource{
		Description: "Fetches the list of the projects",
		ReadContext: dataSourceProjectsRead,
		Schema: map[string]*schema.Schema{
			"result": {
				Description: "The object that holds the results",
				Type:        schema.TypeList,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"id": {
							Description: "ID of the project",
							Type:        schema.TypeString, Computed: true},
						"name": {
							Description: "System name of the project, assigned by the API",
							Type:        schema.TypeString, Computed: true},
						"display_name": {
							Description: "Project name shown in the control panel",
							Type:        schema.TypeString, Computed: true},
						"description": {
							Description: "Project description",
							Type:        schema.TypeString, Computed: true},
						"status": {
							Description: "Current lifecycle status of the project. Deleted projects are included, with status `DELETED`",
							Type:        schema.TypeString, Computed: true},
						"switch_status": {
							Description: "Power switch position reported by the API (`ON`/`OFF`)",
							Type:        schema.TypeString, Computed: true},
						"created_in": {
							Description: "Timestamp the project was created",
							Type:        schema.TypeString, Computed: true},
						"stopping_reason": {
							Description: "A reason the project was stopped",
							Type:        schema.TypeString, Computed: true},
						"has_abuse": {
							Description: "Is the project has an abuse issues",
							Type:        schema.TypeBool, Computed: true},
					},
				},
			},
		},
	}
}

func dataSourceProjectsRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	projects, err := cli.ListProjects(ctx)
	if err != nil {
		return diag.FromErr(err)
	}
	if e := d.Set("result", flattenProjectResults(projects)); e != nil {
		return diag.FromErr(e)
	}
	d.SetId(strconv.FormatInt(time.Now().Unix(), 10))
	return nil
}

func flattenProjectResults(pr []cloapi.Project) []interface{} {
	res := make([]interface{}, 0, len(pr))
	for _, p := range pr {
		res = append(res, map[string]interface{}{
			"id":              p.ID,
			"name":            p.Name,
			"display_name":    p.DisplayName,
			"description":     p.Description,
			"status":          p.Status,
			"switch_status":   p.SwitchStatus,
			"has_abuse":       p.HasAbuse,
			"created_in":      p.CreatedIn,
			"stopping_reason": p.StoppingReason,
		})
	}
	return res
}
