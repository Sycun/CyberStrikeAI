package update

import (
	"os"
	"strings"
)

// ContainerModeReason identifies update actions refused because the service is
// running inside a container image rather than a mutable source installation.
const ContainerModeReason = "container_mode"

// ContainerModeMessage explains how to upgrade a containerized deployment.
const ContainerModeMessage = "this instance is running in Docker container mode; pulling source and rebuilding inside the container are disabled. Upgrade by pulling a new image or rebuilding (for example: docker compose pull && docker compose up -d)."

// ContainerMode reports whether this process was launched in container deployment
// mode (controlled via CYBERSTRIKE_CONTAINER=1|true|yes|docker|container).
// Using an explicit environment marker keeps unit tests running inside CI containers
// unaffected unless container mode is intentionally enabled.
func ContainerMode() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CYBERSTRIKE_CONTAINER"))) {
	case "1", "true", "yes", "docker", "container":
		return true
	default:
		return false
	}
}

// ContainerModeError returns the structured refusal error for in-place source updates
// when running in container mode.
func ContainerModeError() *Error {
	return &Error{
		Reason:  ContainerModeReason,
		Message: ContainerModeMessage,
	}
}
