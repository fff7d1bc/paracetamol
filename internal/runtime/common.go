// Package runtime constructs confined application Podman commands.
package runtime

import (
	"fmt"
	"strings"
)

func containerListen(host string) string {
	if strings.Contains(host, ":") {
		return "::"
	}
	return "0.0.0.0"
}

func publicationNetwork(host string) []string {
	if host == "0.0.0.0" {
		return []string{"--network", "pasta:-4"}
	}
	return nil
}

func publishedPort(host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s:%d:%d/tcp", host, port, port)
}

func dynamicallyPublishedPort(host string, containerPort int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s::%d/tcp", host, containerPort)
}

func readOnlySharedSuffix(suffix string) string {
	suffix = strings.Replace(suffix, ":rw", ":ro", 1)
	return strings.Replace(suffix, ",Z", ",z", 1)
}

// Managed content is already labeled by the installer's shared-content label.
// Mount it read-only without a relabel suffix: repeating :z on the managed
// models tree changes ctime even when the label is already shared, which
// invalidates verification receipts. External model files still use a
// file-scoped shared relabel because they are not installer-labeled.
func readOnlyManagedSuffix(suffix string) string {
	suffix = strings.Replace(suffix, ":rw", ":ro", 1)
	suffix = strings.ReplaceAll(suffix, ",Z", "")
	return strings.ReplaceAll(suffix, ",z", "")
}

func gpuDeviceArguments(renderNodes []string) []string {
	arguments := []string{"--device", "/dev/kfd"}
	for _, node := range renderNodes {
		arguments = append(arguments, "--device", node)
	}
	return arguments
}

func env(arguments []string, name string, value any) []string {
	return append(arguments, "--env", fmt.Sprintf("%s=%v", name, value))
}

func boolInt(value bool) string {
	if value {
		return "1"
	}
	return "0"
}
