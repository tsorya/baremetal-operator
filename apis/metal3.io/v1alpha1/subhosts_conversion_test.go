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

package v1alpha1

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	metal3apiv1beta1 "github.com/metal3-io/baremetal-operator/apis/metal3.io/v1beta1"
)

func TestSubHostsConversionRoundTrip(t *testing.T) {
	src := &BareMetalHost{
		Spec: BareMetalHostSpec{SubHosts: []SubHostSpec{{
			Name:                   "dpu0",
			BMC:                    BMCDetails{Address: "redfish://10.0.0.2", CredentialsName: "dpu0-bmc"},
			PowerOffPolicy:         SubHostPowerOffBeforeParent,
			PowerOffAction:         SubHostPowerOffActionSoft,
			PowerOffStateDetection: SubHostPowerOffStateDetectionStandbyOffline,
		}}},
		Status: BareMetalHostStatus{SubHosts: []SubHostStatus{{
			Name:               "dpu0",
			IronicNodeID:       "child-uuid",
			CredentialsVersion: "42",
		}}},
	}
	hub := &metal3apiv1beta1.BareMetalHost{}
	if err := src.ConvertTo(hub); err != nil {
		t.Fatalf("ConvertTo: %v", err)
	}
	dst := &BareMetalHost{}
	if err := dst.ConvertFrom(hub); err != nil {
		t.Fatalf("ConvertFrom: %v", err)
	}
	if diff := cmp.Diff(src.Spec.SubHosts, dst.Spec.SubHosts); diff != "" {
		t.Errorf("spec subHosts mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(src.Status.SubHosts, dst.Status.SubHosts); diff != "" {
		t.Errorf("status subHosts mismatch (-want +got):\n%s", diff)
	}
}
