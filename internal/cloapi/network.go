package cloapi

import (
	"context"

	gen "github.com/clo-ru/cloapi-go-client/v3"
)

// Network is the provider-facing view of a project network. The API's
// is_private field is left out: it is always true.
type Network struct {
	ID             string
	SubnetAddress  string
	Gateway        string
	Mode           string // L2 or L3
	Status         string // ACTIVE, DOWN, BUILD or ERROR
	External       bool
	DdosProtection bool
}

func networkFromSchema(n *gen.NetworkSchema) Network {
	return Network{
		ID:             n.Id,
		SubnetAddress:  n.SubnetAddress,
		Gateway:        n.Gateway,
		Mode:           n.Mode,
		Status:         n.Status,
		External:       n.External,
		DdosProtection: n.DdosProtection,
	}
}

// ListNetworks returns the project's networks. The API has no default page
// limit, so this is the full list. Networks a virtual router creates for
// itself are not included.
func (c *Client) ListNetworks(ctx context.Context, projectID string) ([]Network, error) {
	resp, err := c.gen.NetworksListWithResponse(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if resp.OK == nil || resp.OK.Result == nil {
		return nil, nil
	}
	items := *resp.OK.Result
	out := make([]Network, 0, len(items))
	for i := range items {
		out = append(out, networkFromSchema(&items[i]))
	}
	return out, nil
}
