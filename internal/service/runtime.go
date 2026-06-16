package service

import (
	"fmt"
	"strings"
)

func GetBlogRuntime(namespace string, releaseName string) BlogRuntime {
	// 列表页进度条基于两个核心工作负载：WordPress Deployment 和 MariaDB StatefulSet。
	wordpress := getWorkloadStatus(namespace, "deployment", releaseName)
	mariadb := getWorkloadStatus(namespace, "statefulset", releaseName+"-mariadb")

	desiredTotal := wordpress.Desired + mariadb.Desired
	readyTotal := wordpress.Ready + mariadb.Ready

	runtime := BlogRuntime{
		Status:         "starting",
		Progress:       0,
		Ready:          false,
		WordPressReady: wordpress.Desired > 0 && wordpress.Ready >= wordpress.Desired && wordpress.Error == "",
		MariaDBReady:   mariadb.Desired > 0 && mariadb.Ready >= mariadb.Desired && mariadb.Error == "",
		WordPress:      wordpress,
		MariaDB:        mariadb,
	}

	if desiredTotal > 0 {
		runtime.Progress = readyTotal * 100 / desiredTotal
	}

	if wordpress.Error != "" || mariadb.Error != "" {
		runtime.Status = "unavailable"
		return runtime
	}

	if desiredTotal == 0 {
		runtime.Status = "stopped"
		return runtime
	}

	if runtime.WordPressReady && runtime.MariaDBReady {
		runtime.Status = "ready"
		runtime.Progress = 100
		runtime.Ready = true
		return runtime
	}

	return runtime
}

func getWorkloadStatus(namespace string, kind string, name string) WorkloadStatus {
	status := WorkloadStatus{
		Kind: kind,
		Name: name,
	}

	result := runCommand(
		"kubectl",
		"get",
		kind,
		name,
		"-n",
		namespace,
		"-o",
		"jsonpath={.spec.replicas},{.status.readyReplicas}",
	)

	if result.Error != "" {
		status.Error = result.Output
		return status
	}

	parts := strings.Split(strings.TrimSpace(result.Output), ",")
	if len(parts) > 0 {
		status.Desired = parseReplicaCount(parts[0])
	}
	if len(parts) > 1 {
		status.Ready = parseReplicaCount(parts[1])
	}

	return status
}

func parseReplicaCount(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}

	var count int
	if _, err := fmt.Sscanf(value, "%d", &count); err != nil {
		return 0
	}
	return count
}
