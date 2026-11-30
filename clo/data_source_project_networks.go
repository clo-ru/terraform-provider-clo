package clo

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func dataSourceProjectNetworks() *schema.Resource {
	return &schema.Resource{
		Description: "Fetches the project's networks. Every project gets a default `L3` network (its local subnet) " +
			"when it is created. The IDs of `L3` networks can be passed to `clo_network_vrouter.private_networks`. " +
			"Networks a virtual router creates for itself are not listed.",
		ReadContext: dataSourceProjectNetworksRead,
		Schema: map[string]*schema.Schema{
			"project_id": {
				Description: "ID of the project",
				Type:        schema.TypeString,
				Required:    true,
			},
			"result": {
				Description: "The project's networks",
				Type:        schema.TypeList,
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"id": {
							Description: "ID of the network",
							Type:        schema.TypeString, Computed: true},
						"subnet_address": {
							Description: "Subnet in CIDR notation, e.g. `10.0.0.0/24`",
							Type:        schema.TypeString, Computed: true},
						"gateway": {
							Description: "Gateway IP address of the subnet",
							Type:        schema.TypeString, Computed: true},
						"mode": {
							Description: "Network mode: `L2` or `L3`",
							Type:        schema.TypeString, Computed: true},
						"status": {
							Description: "Network status: `ACTIVE`, `DOWN`, `BUILD` or `ERROR`",
							Type:        schema.TypeString, Computed: true},
						"external": {
							Description: "Whether the network is external",
							Type:        schema.TypeBool, Computed: true},
						"ddos_protection": {
							Description: "Whether the network is DDoS-protected",
							Type:        schema.TypeBool, Computed: true},
					},
				},
			},
		},
	}
}

func dataSourceProjectNetworksRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	projectID := d.Get("project_id").(string)
	networks, err := cli.ListNetworks(ctx, projectID)
	if err != nil {
		return diag.FromErr(err)
	}
	res := make([]interface{}, 0, len(networks))
	for _, n := range networks {
		res = append(res, map[string]interface{}{
			"id":              n.ID,
			"subnet_address":  n.SubnetAddress,
			"gateway":         n.Gateway,
			"mode":            n.Mode,
			"status":          n.Status,
			"external":        n.External,
			"ddos_protection": n.DdosProtection,
		})
	}
	if e := d.Set("result", res); e != nil {
		return diag.FromErr(e)
	}
	d.SetId(projectID)
	return nil
}
