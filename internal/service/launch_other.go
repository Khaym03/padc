//go:build !windows

package service

import (
	"fmt"
	"regexp"
	"strings"
)

var reWorkflowID = regexp.MustCompile(`^[0-9a-fA-F-]+$`)

func launchPADWorkflow(workflowID string) error {
	id := strings.TrimSpace(workflowID)
	if id == "" || !reWorkflowID.MatchString(id) {
		return fmt.Errorf("invalid PAD workflow ID %q", workflowID)
	}
	return fmt.Errorf("PAD test execution via ms-powerautomate:// is only supported on Windows (workflowId=%s)", id)
}
