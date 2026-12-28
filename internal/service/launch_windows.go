//go:build windows

package service

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var reWorkflowID = regexp.MustCompile(`^[0-9a-fA-F-]+$`)

func launchPADWorkflow(workflowID string) error {
	id := strings.TrimSpace(workflowID)
	if id == "" || !reWorkflowID.MatchString(id) {
		return fmt.Errorf("invalid PAD workflow ID %q", workflowID)
	}
	uri := "ms-powerautomate:/console/flow/run?workflowId=" + id
	if err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", uri).Start(); err != nil {
		return fmt.Errorf("launch %s: %w", uri, err)
	}
	return nil
}
