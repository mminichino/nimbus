// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func ec2Tags(m map[string]string) []types.Tag {
	if len(m) == 0 {
		return nil
	}
	out := make([]types.Tag, 0, len(m))
	for k, v := range m {
		kk, vv := k, v
		out = append(out, types.Tag{Key: &kk, Value: &vv})
	}
	return out
}

func tagSpecs(resourceType types.ResourceType, tags map[string]string) []types.TagSpecification {
	if len(tags) == 0 {
		return nil
	}
	return []types.TagSpecification{{ResourceType: resourceType, Tags: ec2Tags(tags)}}
}

func tagsToMap(ts []types.Tag) map[string]string {
	out := map[string]string{}
	for _, t := range ts {
		if t.Key != nil && t.Value != nil {
			out[*t.Key] = *t.Value
		}
	}
	return out
}
