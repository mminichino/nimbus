// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
)

func mapAWSError(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unauthorized") || strings.Contains(msg, "accessdenied") ||
		strings.Contains(msg, "invalidclienttokenid") || strings.Contains(msg, "authfailure"):
		return errs.E(errs.ErrAuth, "%v", err)
	case strings.Contains(msg, "requestlimitexceeded") || strings.Contains(msg, "throttl"):
		return errs.E(errs.ErrCloudTransient, "%v", err)
	case strings.Contains(msg, "limitexceeded") || strings.Contains(msg, "quota"):
		return errs.E(errs.ErrQuota, "%v", err)
	case strings.Contains(msg, "insufficientinstancecapacity") || strings.Contains(msg, "capacity"):
		return errs.E(errs.ErrCloudTransient, "%v", err)
	default:
		return err
	}
}

func isDependencyViolation(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "dependencyviolation")
}
