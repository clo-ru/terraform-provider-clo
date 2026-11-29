package clo

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/clo-ru/terraform-provider-clo/v2/internal/cloapi"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const (
	activeInstance   = "ACTIVE"
	stoppedInstance  = "STOPPED"
	creatingInstance = "BUILDING"
	startingInstance = "STARTING"
	stoppingInstance = "STOPPING"
	resizingInstance = "RESIZING"
	deletingInstance = "DELETING"
	deletedInstance  = "DELETED"

	switchOnServer = "ON"
)

func resourceInstance() *schema.Resource {
	return &schema.Resource{
		Description:   "Project compute instance",
		ReadContext:   resourceInstanceRead,
		CreateContext: resourceInstanceCreate,
		UpdateContext: resourceInstanceUpdate,
		DeleteContext: resourceInstanceDelete,
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(30 * time.Minute),
			Read:   schema.DefaultTimeout(1 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},
		Schema: map[string]*schema.Schema{
			"project_id": {
				Description: "ID of the project where the instance should be created",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"name": {
				Description: "Name of the instance. Changing it renames the instance in place.",
				Type:        schema.TypeString,
				Required:    true,
			},
			"password": {
				Description: "Password for the new instance",
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
			},
			"image_id": {
				Description: "ID of the image that will be using",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"flavor_ram": {
				Description: "Amount of RAM of the new instance",
				Type:        schema.TypeInt,
				Required:    true,
			},
			"flavor_vcpus": {
				Description: "Number of VCPU of the new instance",
				Type:        schema.TypeInt,
				Required:    true,
			},
			"block_device": {
				Description: "Disk data for the new instance",
				Type:        schema.TypeList,
				Required:    true,
				ForceNew:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"bootable": {
							Description: "Is the disk bootable",
							Type:        schema.TypeBool,
							Required:    true,
						},
						"storage_type": {
							Description: "Storage type of the new disk. Could be `volume` or `local`",
							Type:        schema.TypeString,
							Required:    true,
						},
						"size": {
							Description: "Requested size of the new disk",
							Type:        schema.TypeInt,
							Required:    true,
						},
					},
				},
			},
			"addresses": {
				Description: "Addresses for the new instance",
				Type:        schema.TypeList,
				Optional:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"external": {
							Description: "Should the new address be the external one",
							Type:        schema.TypeBool,
							Required:    true,
							ForceNew:    true,
						},
						"version": {
							Description: "Version of the new address. Could be `4` or `6`",
							Type:        schema.TypeInt,
							Required:    true,
							ForceNew:    true,
						},
						"address_id": {
							Description: "Use an existing IP with a provided ID",
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
						},
						"ddos_protection": {
							Description: "Should the new address be protected from DDoS",
							Type:        schema.TypeBool,
							Required:    true,
							ForceNew:    true,
						},
						"bandwidth": {
							Description: "Max address bandwidth, must be 100 or 1024",
							Type:        schema.TypeInt,
							Optional:    true,
						},
					},
				},
			},
			"keypairs": {
				Description: "The list contains the SSH-keypairs IDs",
				Type:        schema.TypeList,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
			},
			"recipe_id": {
				Description: "ID of the recipe that will be installed on the instance",
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
			},
			"user_data": {
				Description: "Cloud-init user data as plain text (e.g. a `#cloud-config` document or a shell script). " +
					"The provider base64-encodes it before sending. It replaces the platform's generated cloud-init, " +
					"so it cannot be combined with `keypairs` or `recipe_id` — put SSH keys in the cloud-config instead. " +
					"The API does not return user data, so changes are not detected outside Terraform; changing it recreates the instance.",
				Type:             schema.TypeString,
				Optional:         true,
				ForceNew:         true,
				ConflictsWith:    []string{"user_data_base64", "keypairs", "recipe_id"},
				ValidateDiagFunc: validateUserData,
			},
			"user_data_base64": {
				Description: "Cloud-init user data that is already base64-encoded, e.g. gzip-compressed output of the " +
					"`cloudinit_config` data source. Sent as-is. Same restrictions as `user_data`.",
				Type:             schema.TypeString,
				Optional:         true,
				ForceNew:         true,
				ConflictsWith:    []string{"user_data", "keypairs", "recipe_id"},
				ValidateDiagFunc: validateUserDataBase64,
			},
			"licenses": {
				Description: "The list contains licences that should be ordered with the instance",
				Type:        schema.TypeList,
				ForceNew:    true,
				Optional:    true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"addon": {
						Type:     schema.TypeString,
						Required: true,
					},
					"name": {
						Type:     schema.TypeString,
						Optional: true,
					},
					"value": {
						Type:     schema.TypeInt,
						Optional: true,
					},
				}},
			},
			"id": {
				Description: "ID of the created instance",
				Type:        schema.TypeString, Computed: true},
			"status": {
				Description: "Current status of the instance",
				Type:        schema.TypeString, Computed: true},
			"switch_status": {
				Description: "Power switch position reported by the API (`ON`/`OFF`)",
				Type:        schema.TypeString, Computed: true},
			"created_in": {
				Description: "Timestamp the instance was created",
				Type:        schema.TypeString, Computed: true},
		},
	}
}

// Actions

func resourceInstanceCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	id, err := cli.CreateServer(ctx, buildServerCreateParams(d))
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId(id)

	if err := waitInstanceState(ctx, id, cli, []string{creatingInstance}, []string{activeInstance}, d.Timeout(schema.TimeoutCreate)); err != nil {
		return diag.FromErr(err)
	}

	if p, ok := d.GetOk("password"); ok {
		if err := cli.ChangeServerPassword(ctx, id, p.(string)); err != nil {
			return diag.FromErr(err)
		}
	}
	return resourceInstanceRead(ctx, d, m)
}

func resourceInstanceUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	servID := d.Id()

	if d.HasChange("name") {
		if err := cli.RenameServer(ctx, servID, d.Get("name").(string)); err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChanges("flavor_ram", "flavor_vcpus") {
		_, ram := d.GetChange("flavor_ram")
		_, vcpus := d.GetChange("flavor_vcpus")
		if err := resizeServer(ctx, servID, vcpus.(int), ram.(int), cli, d); err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("password") {
		_, c := d.GetChange("password")
		if err := cli.ChangeServerPassword(ctx, servID, c.(string)); err != nil {
			return diag.FromErr(err)
		}
	}

	return resourceInstanceRead(ctx, d, m)
}

func resourceInstanceRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	cli := m.(*providerMeta).v3
	srv, err := cli.GetServer(ctx, d.Id())
	if cloapi.IsNotFound(err) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return diag.FromErr(err)
	}

	fields := map[string]interface{}{
		"id":            srv.ID,
		"name":          srv.Name,
		"status":        srv.Status,
		"switch_status": srv.SwitchStatus,
		"created_in":    srv.CreatedIn,
	}
	for k, val := range fields {
		if e := d.Set(k, val); e != nil {
			return diag.FromErr(e)
		}
	}
	return nil
}

func resourceInstanceDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	servID := d.Id()
	cli := m.(*providerMeta).v3

	srv, err := cli.GetServer(ctx, servID)
	if err != nil {
		return diag.FromErr(err)
	}

	var deleteVolumes []string
	for _, disk := range srv.Disks {
		if strings.ToLower(disk.StorageType) == "volume" {
			deleteVolumes = append(deleteVolumes, disk.ID)
		}
	}

	if err := cli.DeleteServer(ctx, servID, srv.Addresses, deleteVolumes); err != nil {
		return diag.FromErr(err)
	}

	if err := waitInstanceDeleted(ctx, servID, cli, d.Timeout(schema.TimeoutDelete)); err != nil {
		return diag.FromErr(err)
	}

	// The API deletes the boot volume after the server: the server returns 404
	// while its volume is still DELETING. Wait for the volumes too, so that
	// "destroyed" means gone, e.g. before the project's delete guard runs.
	for _, volID := range deleteVolumes {
		if err := waitVolumeDeleted(ctx, volID, cli, d.Timeout(schema.TimeoutDelete)); err != nil {
			return diag.FromErr(fmt.Errorf("server %s deleted, but waiting for its volume %s to be deleted failed: %w", servID, volID, err))
		}
	}
	return nil
}

// Helpers

func buildServerCreateParams(d *schema.ResourceData) cloapi.ServerCreateParams {
	return cloapi.ServerCreateParams{
		ProjectID:   d.Get("project_id").(string),
		Name:        d.Get("name").(string),
		ImageID:     d.Get("image_id").(string),
		FlavorRam:   d.Get("flavor_ram").(int),
		FlavorVcpus: d.Get("flavor_vcpus").(int),
		RecipeID:    optString(d, "recipe_id"),
		Storages:    buildInstanceStorages(d),
		Addresses:   buildInstanceAddresses(d),
		Licenses:    buildInstanceLicenses(d),
		Keypairs:    buildInstanceKeypairs(d),
		UserData:    buildInstanceUserData(d),
	}
}

// maxUserDataSize is Nova's limit on the base64-encoded user_data field.
const maxUserDataSize = 65535

// buildInstanceUserData returns the base64 payload the API expects. The API
// forwards user_data to Nova untouched, and Nova rejects non-base64 input only
// after the create call has returned, leaving the server in ERROR, so encoding
// must happen here.
func buildInstanceUserData(d *schema.ResourceData) string {
	if v, ok := d.GetOk("user_data"); ok {
		return base64.StdEncoding.EncodeToString([]byte(v.(string)))
	}
	return optString(d, "user_data_base64")
}

func validateUserData(v interface{}, p cty.Path) diag.Diagnostics {
	if n := base64.StdEncoding.EncodedLen(len(v.(string))); n > maxUserDataSize {
		return diag.Errorf("user_data is %d bytes once base64-encoded; the limit is %d", n, maxUserDataSize)
	}
	return nil
}

func validateUserDataBase64(v interface{}, p cty.Path) diag.Diagnostics {
	s := v.(string)
	if _, err := base64.StdEncoding.DecodeString(s); err != nil {
		return diag.Errorf("user_data_base64 must be valid standard base64: %s", err)
	}
	if len(s) > maxUserDataSize {
		return diag.Errorf("user_data_base64 is %d bytes; the limit is %d", len(s), maxUserDataSize)
	}
	return nil
}

func optString(d *schema.ResourceData, key string) string {
	if v, ok := d.GetOk(key); ok {
		return v.(string)
	}
	return ""
}

func buildInstanceKeypairs(d *schema.ResourceData) []string {
	ks, ok := d.GetOk("keypairs")
	if !ok {
		return nil
	}
	kp := ks.([]interface{})
	keyPairs := make([]string, len(kp))
	for i, v := range kp {
		keyPairs[i] = v.(string)
	}
	return keyPairs
}

func buildInstanceLicenses(d *schema.ResourceData) []cloapi.ServerLicense {
	v, ok := d.GetOk("licenses")
	if !ok {
		return nil
	}
	var out []cloapi.ServerLicense
	for _, l := range v.([]interface{}) {
		m := l.(map[string]interface{})
		lic := cloapi.ServerLicense{}
		if x, ok := m["addon"]; ok {
			lic.Addon = x.(string)
		}
		if x, ok := m["name"]; ok {
			lic.Name = x.(string)
		}
		out = append(out, lic)
	}
	return out
}

func buildInstanceStorages(d *schema.ResourceData) []cloapi.ServerStorage {
	v, ok := d.GetOk("block_device")
	if !ok {
		return nil
	}
	var out []cloapi.ServerStorage
	for _, stor := range v.([]any) {
		m := stor.(map[string]any)
		s := cloapi.ServerStorage{}
		if x, ok := m["size"]; ok {
			s.Size = x.(int)
		}
		if x, ok := m["bootable"]; ok {
			s.Bootable = x.(bool)
		}
		if x, ok := m["storage_type"]; ok {
			s.StorageType = x.(string)
		}
		out = append(out, s)
	}
	return out
}

func buildInstanceAddresses(d *schema.ResourceData) []cloapi.ServerAddress {
	v, ok := d.GetOk("addresses")
	if !ok {
		return nil
	}
	var out []cloapi.ServerAddress
	for _, adr := range v.([]any) {
		m := adr.(map[string]any)
		a := cloapi.ServerAddress{}
		if x, ok := m["external"]; ok {
			a.External = x.(bool)
		}
		if x, ok := m["address_id"]; ok {
			a.AddressID = x.(string)
		}
		if x, ok := m["version"]; ok {
			a.Version = x.(int)
		}
		if x, ok := m["ddos_protection"]; ok {
			a.DdosProtection = x.(bool)
		}
		if x, ok := m["bandwidth"]; ok {
			a.Bandwidth = x.(int)
		}
		out = append(out, a)
	}
	return out
}

// Waiters
func waitInstanceDeleted(ctx context.Context, serverId string, cli *cloapi.Client, timeout time.Duration) error {
	return waitForState(ctx, timeout, []string{deletingInstance}, []string{deletedInstance}, func() (interface{}, string, error) {
		srv, err := cli.GetServer(ctx, serverId)
		if cloapi.IsNotFound(err) {
			return struct{}{}, deletedInstance, nil
		}
		if err != nil {
			return nil, "", err
		}
		return srv, srv.Status, nil
	})
}

func waitInstanceState(ctx context.Context, serverId string, cli *cloapi.Client, pending []string, target []string, timeout time.Duration) error {
	return waitForState(ctx, timeout, pending, target, func() (interface{}, string, error) {
		srv, err := cli.GetServer(ctx, serverId)
		if err != nil {
			return nil, "", err
		}
		return srv, srv.Status, nil
	})
}

// waitInstanceEnabled waits for the instance to settle running (ACTIVE) or
// stopped (STOPPED) after a Start/Stop. Failure statuses are not in the pending
// set, so StateChangeConf surfaces them as a failure instead of hanging.
func waitInstanceEnabled(ctx context.Context, id string, cli *cloapi.Client, enabled bool, timeout time.Duration) error {
	if enabled {
		return waitInstanceState(ctx, id, cli, []string{stoppedInstance, startingInstance}, []string{activeInstance}, timeout)
	}
	return waitInstanceState(ctx, id, cli, []string{activeInstance, stoppingInstance}, []string{stoppedInstance}, timeout)
}

func resizeServer(ctx context.Context, id string, vcpus int, ram int, cli *cloapi.Client, d *schema.ResourceData) error {
	if err := cli.ResizeServer(ctx, id, ram, vcpus); err != nil {
		return err
	}
	return waitInstanceState(ctx, id, cli, []string{resizingInstance}, []string{activeInstance, stoppedInstance}, d.Timeout(schema.TimeoutUpdate))
}
