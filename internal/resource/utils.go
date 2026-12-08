package resource

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"terraform-provider-eci/internal/api"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// eci-api returns ids in lower case, so any other spelling would not match state after apply.
var regexpUuid = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

func uuidValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(regexpUuid, "must be a lower case UUID")}
}

func addResourceError(
	diags *diag.Diagnostics,
	summary string,
	resourceId string,
	err error,
) {
	var detail string
	if resourceId == "" {
		detail = fmt.Sprintf("reason: %s", err.Error())
	} else {
		detail = fmt.Sprintf("reason: %s (resource id: %s)", err.Error(), resourceId)
	}

	(*diags).AddError(summary, detail)
}

func isResourceDeleted(err error, resourceKey string, deletedStatus string) (string, error) {
	if err == nil {
		return "successfully deleted", nil
	}

	if isNotFound(err) {
		return "resource does not exist", nil
	}

	if isUnexpectedStatus(err, resourceKey, deletedStatus) {
		return "resource is already deleted", nil
	}

	return "", err
}

// isUnexpectedStatus reports whether err is a 409 unexpected_status with the given status.
func isUnexpectedStatus(err error, resourceKey string, status string) bool {
	var apiError *api.APIError
	if !errors.As(err, &apiError) || apiError.HttpCode != 409 ||
		!apiError.IsCode("unexpected_status") || apiError.Detail == nil {
		return false
	}

	resource, ok := (*apiError.Detail)[resourceKey].(map[string]interface{})
	return ok && resource["status"] == status
}

// isRetryable reports whether polling may succeed later: network errors, 429 and 5xx.
func isRetryable(err error) bool {
	var apiError *api.APIError
	if !errors.As(err, &apiError) {
		return true
	}
	return apiError.HttpCode == 429 || apiError.HttpCode >= 500
}

// sleep is replaced in tests.
var sleep = time.Sleep

func waitStatus(
	getStatus func() (*string, error), targetStatuses []string, maxRetry int,
) (*string, diag.Diagnostics) {
	diags := diag.Diagnostics{}

	for retryIndex := 0; retryIndex < maxRetry; retryIndex++ {
		status, err := getStatus()

		switch {
		case err != nil && !isRetryable(err):
			diags.AddError("failed to get status", err.Error())
			return nil, diags
		case err != nil:
			diags.Append(diag.NewWarningDiagnostic(
				"failed to get status",
				fmt.Sprintf("retry: %d (err: %s)", retryIndex, err.Error()),
			))
		default:
			for _, targetStatus := range targetStatuses {
				if targetStatus == *status {
					return &targetStatus, diags
				}
			}
		}

		// Back off on errors too, so a short API outage does not use up every retry at once.
		sleep(time.Duration(min(0.5+math.Pow(2, float64(retryIndex)), 15)) * time.Second)
	}

	diags.Append(diag.NewErrorDiagnostic("unexpected status", "reached maximum retry"))
	return nil, diags
}

// waitUntil polls until target, stopping early once deletion starts since target is then unreachable.
func waitUntil(getStatus func() (*string, error), target string, maxRetry int) diag.Diagnostics {
	status, diags := waitStatus(getStatus, []string{target, "deleting", "deleted"}, maxRetry)
	if status != nil && *status != target {
		diags.AddError(
			"unexpected status",
			fmt.Sprintf("status is %s; it will not become %s", *status, target),
		)
	}
	return diags
}

// eci-api reports a missing resource as 409 not_found.
func isNotFound(err error) bool {
	var apiError *api.APIError
	return errors.As(err, &apiError) &&
		(apiError.HttpCode == 404 || (apiError.HttpCode == 409 && apiError.IsCode("not_found")))
}

// waitDeleted polls until the resource is deleted, treating not found as deleted.
func waitDeleted(getStatus func() (*string, error), maxRetry int) diag.Diagnostics {
	_, diags := waitStatus(
		func() (*string, error) {
			status, err := getStatus()
			if isNotFound(err) {
				deleted := "deleted"
				return &deleted, nil
			}
			return status, err
		},
		[]string{"deleted"},
		maxRetry,
	)
	return diags
}
