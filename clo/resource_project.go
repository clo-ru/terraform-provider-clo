package clo

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clo-ru/terraform-provider-clo/v2/internal/cloapi"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// Project lifecycle statuses, per the account service. Start and stop are
// synchronous at the project level (the API returns once the status is
// ACTIVE/STOPPED); create and delete are not.
const (
	activeProject        = "ACTIVE"
	stoppedProject       = "STOPPED"
	creatingProject      = "CREATING"
	processingProject    = "PROCESSING"
	startingProject      = "STARTING"
	stoppingProject      = "STOPPING"
	deletingProject      = "DELETING"
	deletedProject       = "DELETED"
	deletionErrorProject = "DELETION_ERROR"

	switchOnProject = "ON"
)

// projectLimitNames are the per-project quotas the API lets users set. In
// Terraform they use underscores; the API uses hyphens (disk_space ->
// disk-space).
var projectLimitNames = []string{"servers", "addresses", "disk_space", "loadbalancer", "dbaas_clusters", "s3_max_space"}

func projectLimitAPIName(tfName string) string { return strings.ReplaceAll(tfName, "_", "-") }
func projectLimitTFName(apiName string) string { return strings.ReplaceAll(apiName, "-", "_") }

func resourceProject() *schema.Resource {
	return &schema.Resource{
		Description: "Manage a project: its name, description, per-project limits and power state.\n\n" +
			"Deleting a project deletes everything in it. To protect against that, destroy fails while the " +
			"project still contains servers, volumes, addresses, load balancers, virtual routers, DBaaS " +
			"clusters, S3 users or snapshots, unless `force_destroy` is set.",
		ReadContext:   resourceProjectRead,
		CreateContext: resourceProjectCreate,
		UpdateContext: resourceProjectUpdate,
		DeleteContext: resourceProjectDelete,
		CustomizeDiff: resourceProjectCustomizeDiff,
		Importer: &schema.ResourceImporter{
			StateContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
				// Not stored by the API; without this, the first plan after import
				// would show force_destroy changing from null to false.
				if err := d.Set("force_destroy", false); err != nil {
					return nil, err
				}
				return []*schema.ResourceData{d}, nil
			},
		},
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Read:   schema.DefaultTimeout(1 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},
		Schema: map[string]*schema.Schema{
			"display_name": {
				Description:      "Project name shown in the control panel. 1–40 characters, unique within the account.",
				Type:             schema.TypeString,
				Required:         true,
				ValidateDiagFunc: validateRuneLength(1, 40),
			},
			"description": {
				Description: "Project description, up to 300 characters. The API can't clear a description, " +
					"so once set it can be changed but not removed.",
				Type:             schema.TypeString,
				Optional:         true,
				ValidateDiagFunc: validateRuneLength(0, 300),
			},
			"limit": {
				Description: "A per-project cap on one resource type. When any `limit` blocks are set, they are " +
					"authoritative: caps that aren't listed are removed, and the project shares the account's limit " +
					"for that resource. When no `limit` blocks are set, Terraform doesn't manage limits at all, so " +
					"removing the last `limit` block leaves the existing caps in place. " +
					"A cap can't be set below the project's current usage or above what the account has available.",
				Type:     schema.TypeSet,
				Optional: true,
				Computed: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"name": {
						Description: "Resource the cap applies to: `" + strings.Join(projectLimitNames, "`, `") +
							"`. Units for `disk_space` and `s3_max_space` are the ones the API reports for the limit.",
						Type:         schema.TypeString,
						Required:     true,
						ValidateFunc: validation.StringInSlice(projectLimitNames, false),
					},
					"max": {
						Description:  "Maximum allowed. `0` means none are allowed.",
						Type:         schema.TypeInt,
						Required:     true,
						ValidateFunc: validation.IntAtLeast(0),
					},
				}},
			},
			"enabled": {
				Description: "Whether the project is switched on. Switching it off stops everything in it. " +
					"Defaults to `true`. This follows your on/off switch, so a project stopped by billing or an " +
					"administrator still reads as `true`; such a project can't be started from Terraform.",
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			"force_destroy": {
				Description: "Allow destroying the project while it still contains resources. Everything in it " +
					"is deleted. Defaults to `false`.",
				Type:     schema.TypeBool,
				Optional: true,
				Default:  false,
			},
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

// Actions

func resourceProjectCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	id, err := cli.CreateProject(ctx, d.Get("display_name").(string), d.Get("description").(string))
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(id)

	if err := waitProjectState(ctx, id, cli, []string{creatingProject, processingProject, startingProject}, []string{activeProject}, d.Timeout(schema.TimeoutCreate)); err != nil {
		return diag.FromErr(err)
	}

	if v, ok := d.GetOk("limit"); ok {
		// Diff against the caps the new project actually has, not an empty set:
		// if it starts with default caps, the blocks are authoritative over those
		// too, and the first apply has to remove them for the next plan to be clean.
		current, err := cli.GetProjectLimits(ctx, id)
		if err != nil {
			return diag.FromErr(fmt.Errorf("project created, but reading its limits failed: %w", err))
		}
		patch := projectLimitsPatch(projectLimitMap(flattenProjectLimits(current)), projectLimitMap(v.(*schema.Set).List()))
		if err := cli.PatchProjectLimits(ctx, id, patch); err != nil {
			return diag.FromErr(fmt.Errorf("project created, but setting its limits failed: %w", err))
		}
	}

	// A new project comes up switched on; only act if the user asked for it off.
	if !d.Get("enabled").(bool) {
		if err := cli.StopProject(ctx, id); err != nil {
			return diag.FromErr(fmt.Errorf("project created, but stopping it failed: %w", err))
		}
	}

	return resourceProjectRead(ctx, d, m)
}

func resourceProjectRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	p, err := cli.GetProject(ctx, d.Id())
	if cloapi.IsNotFound(err) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.FromErr(err)
	}
	limits, err := cli.GetProjectLimits(ctx, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	fields := map[string]interface{}{
		"display_name":    p.DisplayName,
		"description":     p.Description,
		"enabled":         p.SwitchStatus == switchOnProject,
		"limit":           flattenProjectLimits(limits),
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

func resourceProjectUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	id := d.Id()

	if d.HasChanges("display_name", "description") {
		var name, desc *string
		if d.HasChange("display_name") {
			v := d.Get("display_name").(string)
			name = &v
		}
		// CustomizeDiff rejects clearing the description, so a change here is always to a non-empty value.
		if d.HasChange("description") {
			v := d.Get("description").(string)
			desc = &v
		}
		if err := cli.UpdateProject(ctx, id, name, desc); err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("limit") {
		o, n := d.GetChange("limit")
		patch := projectLimitsPatch(projectLimitMap(o.(*schema.Set).List()), projectLimitMap(n.(*schema.Set).List()))
		if err := cli.PatchProjectLimits(ctx, id, patch); err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("enabled") {
		var err error
		if d.Get("enabled").(bool) {
			err = cli.StartProject(ctx, id)
		} else {
			err = cli.StopProject(ctx, id)
		}
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return resourceProjectRead(ctx, d, m)
}

func resourceProjectDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	id := d.Id()

	if !d.Get("force_destroy").(bool) {
		contents, err := projectContents(ctx, cli, id)
		if err != nil {
			return diag.FromErr(fmt.Errorf("checking whether the project is empty: %w", err))
		}
		if len(contents) > 0 {
			return diag.Errorf("project %s still contains %s. Deleting it would delete all of them. "+
				"Remove them first, or set force_destroy = true (and apply) to delete the project with everything in it",
				id, strings.Join(contents, ", "))
		}
	}

	if err := cli.DeleteProject(ctx, id); err != nil {
		return diag.FromErr(err)
	}
	if err := waitProjectDeleted(ctx, id, cli, d.Timeout(schema.TimeoutDelete)); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceProjectCustomizeDiff(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
	if d.Id() == "" || !d.HasChange("description") {
		return nil
	}
	if o, n := d.GetChange("description"); o.(string) != "" && n.(string) == "" {
		return fmt.Errorf("description can't be removed: the API can only change it to another non-empty value")
	}
	return nil
}

// Helpers

// projectLimitsPatch returns the API patch that turns the old caps into the
// new ones (both keyed by Terraform name): changed or added caps get their
// value, and caps that are no longer listed get nil, which removes them.
func projectLimitsPatch(oldMax, newMax map[string]int) map[string]*int {
	patch := map[string]*int{}
	for name, v := range newMax {
		if ov, ok := oldMax[name]; !ok || ov != v {
			v := v
			patch[projectLimitAPIName(name)] = &v
		}
	}
	for name := range oldMax {
		if _, ok := newMax[name]; !ok {
			patch[projectLimitAPIName(name)] = nil
		}
	}
	return patch
}

// projectLimitMap turns limit blocks ({name, max} maps) into name -> max.
func projectLimitMap(blocks []interface{}) map[string]int {
	out := map[string]int{}
	for _, raw := range blocks {
		l := raw.(map[string]interface{})
		out[l["name"].(string)] = l["max"].(int)
	}
	return out
}

// flattenProjectLimits keeps only the caps users can set and that are
// actually in effect; a disabled quota (nil Max) means no per-project cap.
func flattenProjectLimits(limits []cloapi.ProjectLimit) []interface{} {
	settable := map[string]bool{}
	for _, n := range projectLimitNames {
		settable[n] = true
	}
	out := []interface{}{}
	for _, l := range limits {
		name := projectLimitTFName(l.Name)
		if l.Max == nil || !settable[name] {
			continue
		}
		out = append(out, map[string]interface{}{"name": name, "max": *l.Max})
	}
	return out
}

// projectContents describes what deleting the project would also delete, e.g.
// ["2 servers", "1 volume"]. Objects stay listed until their deletion has
// finished; the resources that delete dependents (e.g. clo_compute_instance
// and its boot volume) wait for that, so whatever Terraform has just destroyed
// doesn't count.
func projectContents(ctx context.Context, cli *cloapi.Client, id string) ([]string, error) {
	counts := map[string]int{}
	count := func(kind string, n int, err error) error {
		if err != nil {
			return fmt.Errorf("listing %s: %w", kind, err)
		}
		counts[kind] = n
		return nil
	}
	servers, err := cli.ListServers(ctx, id)
	if err := count("server", len(servers), err); err != nil {
		return nil, err
	}
	volumes, err := cli.ListVolumes(ctx, id)
	if err := count("volume", len(volumes), err); err != nil {
		return nil, err
	}
	addresses, err := cli.ListAddresses(ctx, id)
	if err := count("address", len(addresses), err); err != nil {
		return nil, err
	}
	lbs, err := cli.ListLoadBalancers(ctx, id)
	if err := count("load balancer", len(lbs), err); err != nil {
		return nil, err
	}
	vrouters, err := cli.ListVrouters(ctx, id)
	if err := count("virtual router", len(vrouters), err); err != nil {
		return nil, err
	}
	clusters, err := cli.ListClusters(ctx, id)
	if err := count("DBaaS cluster", len(clusters), err); err != nil {
		return nil, err
	}
	s3users, err := cli.ListS3Users(ctx, id)
	if err := count("S3 user", len(s3users), err); err != nil {
		return nil, err
	}
	snapshots, err := cli.ListSnapshots(ctx, id)
	if err := count("snapshot", len(snapshots), err); err != nil {
		return nil, err
	}
	return describeCounts(counts), nil
}

// describeCounts renders non-zero counts as sorted "N kind(s)" phrases.
func describeCounts(counts map[string]int) []string {
	var out []string
	for kind, n := range counts {
		if n == 0 {
			continue
		}
		if n != 1 {
			if strings.HasSuffix(kind, "s") {
				kind += "es"
			} else {
				kind += "s"
			}
		}
		out = append(out, fmt.Sprintf("%d %s", n, kind))
	}
	sort.Strings(out)
	return out
}

// validateRuneLength checks length in characters, not bytes, so names in
// Cyrillic get the same limits as the API applies.
func validateRuneLength(min, max int) schema.SchemaValidateDiagFunc {
	return func(v interface{}, _ cty.Path) diag.Diagnostics {
		if n := utf8.RuneCountInString(v.(string)); n < min || n > max {
			return diag.Errorf("must be between %d and %d characters, got %d", min, max, n)
		}
		return nil
	}
}

// Waiters

func waitProjectState(ctx context.Context, id string, cli *cloapi.Client, pending, target []string, timeout time.Duration) error {
	return waitForState(ctx, timeout, pending, target, func() (interface{}, string, error) {
		p, err := cli.GetProject(ctx, id)
		if err != nil {
			return nil, "", err
		}
		return p, p.Status, nil
	})
}

// waitProjectDeleted waits until the project is gone. The API reports DELETING
// while the infrastructure is torn down, then 404. DELETION_ERROR is not in the
// pending set, so it fails the wait instead of hanging.
func waitProjectDeleted(ctx context.Context, id string, cli *cloapi.Client, timeout time.Duration) error {
	pending := []string{activeProject, stoppedProject, processingProject, stoppingProject, deletingProject}
	err := waitForState(ctx, timeout, pending, []string{deletedProject}, func() (interface{}, string, error) {
		p, err := cli.GetProject(ctx, id)
		if cloapi.IsNotFound(err) {
			return struct{}{}, deletedProject, nil
		}
		if err != nil {
			return nil, "", err
		}
		return p, p.Status, nil
	})
	if err != nil && strings.Contains(err.Error(), deletionErrorProject) {
		return fmt.Errorf("the API failed to delete project %s (status %s); retry, or contact support if it persists: %w", id, deletionErrorProject, err)
	}
	return err
}
