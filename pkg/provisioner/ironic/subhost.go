/*
Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package ironic

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack/baremetal/v1/nodes"
	metal3api "github.com/metal3-io/baremetal-operator/apis/metal3.io/v1alpha1"
	"github.com/metal3-io/baremetal-operator/pkg/hardwareutils/bmc"
	"github.com/metal3-io/baremetal-operator/pkg/provisioner"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	ironicPowerOff     = "power off"
	ironicSoftPowerOff = "soft power off"
)

func subHostNodeName(meta metav1.ObjectMeta, name string) string {
	return fmt.Sprintf("%s%s%s", ironicNodeName(meta), nameSeparator, name)
}

func setSubHostPowerOffDriverInfo(driverInfo map[string]any, data provisioner.SubHostData) {
	beforeParent := data.PowerOffPolicy != metal3api.SubHostPowerOffNone

	driverInfo["has_dedicated_power_supply"] = !beforeParent
	driverInfo["child_power_off_action"] = ironicPowerOff
	driverInfo["child_power_off_with_parent"] = false
	driverInfo["redfish_require_standby_offline"] = beforeParent &&
		data.PowerOffStateDetection == metal3api.SubHostPowerOffStateDetectionStandbyOffline

	if beforeParent && data.PowerOffAction == metal3api.SubHostPowerOffActionSoft {
		driverInfo["child_power_off_action"] = ironicSoftPowerOff
		// A soft parent power-off leaves the hardware powered, so the child
		// must be shut down explicitly before the host OS goes down.
		driverInfo["child_power_off_with_parent"] = true
	}
}

// subHostDriverInfoChanged compares the driver_info fields BMO manages. The
// password is not returned by Ironic, so credential changes are detected by
// the caller through CredentialsChanged.
func subHostDriverInfoChanged(desired, actual map[string]any) bool {
	for key, desiredValue := range desired {
		if key == "password" || strings.HasSuffix(key, "_password") {
			continue
		}
		if !reflect.DeepEqual(actual[key], desiredValue) {
			return true
		}
	}
	return false
}

func (p *ironicProvisioner) EnsureSubHost(ctx context.Context, data provisioner.SubHostData) (string, provisioner.Result, error) {
	access, err := bmc.NewAccessDetails(data.BMCAddress, data.DisableCertificateVerification)
	if err != nil {
		return "", provisioner.Result{}, fmt.Errorf("failed to parse sub-host BMC address: %w", err)
	}

	driverInfo := access.DriverInfo(data.BMCCredentials)
	setSubHostPowerOffDriverInfo(driverInfo, data)
	nodeName := subHostNodeName(p.objectMeta, data.Name)

	var node *nodes.Node
	if data.ProvisionerID != "" {
		node, err = nodes.Get(ctx, p.client, data.ProvisionerID).Extract()
		if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
			node = nil
		} else if err != nil {
			return "", provisioner.Result{}, fmt.Errorf("failed to get sub-host node %s: %w", data.ProvisionerID, err)
		}
	}

	if node == nil {
		node, err = nodes.Get(ctx, p.client, nodeName).Extract()
		if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
			node = nil
		} else if err != nil {
			return "", provisioner.Result{}, fmt.Errorf("failed to find sub-host node %s: %w", nodeName, err)
		}
	}

	if node == nil {
		inspectInterface := access.InspectInterface()
		if inspectInterface == "" {
			inspectInterface = "agent"
		}
		node, err = nodes.Create(ctx, p.client, nodes.CreateOpts{
			Name:                nodeName,
			Driver:              access.Driver(),
			DriverInfo:          driverInfo,
			BIOSInterface:       access.BIOSInterface(),
			BootInterface:       access.BootInterface(),
			DeployInterface:     "direct",
			InspectInterface:    inspectInterface,
			FirmwareInterface:   access.FirmwareInterface(),
			ManagementInterface: access.ManagementInterface(),
			PowerInterface:      access.PowerInterface(),
			RAIDInterface:       access.RAIDInterface(),
			VendorInterface:     access.VendorInterface(),
		}).Extract()
		if err != nil {
			return "", provisioner.Result{}, fmt.Errorf("failed to create sub-host node: %w", err)
		}

		if data.ParentUUID != "" {
			updates := nodes.UpdateOpts{
				nodes.UpdateOperation{Op: nodes.AddOp, Path: "/parent_node", Value: data.ParentUUID},
			}
			if _, err := nodes.Update(ctx, p.client, node.UUID, updates).Extract(); err != nil {
				return node.UUID, provisioner.Result{}, fmt.Errorf("failed to set parent for sub-host node %s: %w", node.UUID, err)
			}
		}
		return node.UUID, provisioner.Result{}, nil
	}

	updates := nodes.UpdateOpts{}
	if data.CredentialsChanged || subHostDriverInfoChanged(driverInfo, node.DriverInfo) {
		updates = append(updates, nodes.UpdateOperation{Op: nodes.ReplaceOp, Path: "/driver_info", Value: driverInfo})
	}
	if node.ParentNode != data.ParentUUID {
		updates = append(updates, nodes.UpdateOperation{Op: nodes.AddOp, Path: "/parent_node", Value: data.ParentUUID})
	}
	if len(updates) == 0 {
		return node.UUID, provisioner.Result{}, nil
	}

	if _, err := nodes.Update(ctx, p.client, node.UUID, updates).Extract(); err != nil {
		return node.UUID, provisioner.Result{}, fmt.Errorf("failed to update sub-host node %s: %w", node.UUID, err)
	}
	return node.UUID, provisioner.Result{}, nil
}

func (p *ironicProvisioner) DeleteSubHost(ctx context.Context, data provisioner.SubHostData) (provisioner.Result, error) {
	id := data.ProvisionerID
	if id == "" {
		if data.Name == "" {
			return provisioner.Result{}, nil
		}
		id = subHostNodeName(p.objectMeta, data.Name)
	}

	err := nodes.Delete(ctx, p.client, id).ExtractErr()
	if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
		return provisioner.Result{}, nil
	}
	if err != nil {
		return provisioner.Result{}, fmt.Errorf("failed to delete sub-host node %s: %w", id, err)
	}
	return provisioner.Result{}, nil
}
