package service

import (
	"bytes"
	"os"
	"os/exec"
)

func runCommand(name string, args ...string) CommandResult {
	// 第一版平台直接调用 kubectl/helm/minikube 命令；以后可以在这里替换成 Kubernetes Go client。
	cmd := exec.Command(name, args...)
	cmd.Env = os.Environ()

	output, err := cmd.CombinedOutput()

	result := CommandResult{
		Command: name + " " + joinArgs(args),
		Output:  string(output),
	}

	if err != nil {
		result.Error = err.Error()
	}

	return result
}

func runCommandWithStdin(stdin string, name string, args ...string) CommandResult {
	cmd := exec.Command(name, args...)
	cmd.Env = os.Environ()
	cmd.Stdin = bytes.NewBufferString(stdin)

	output, err := cmd.CombinedOutput()

	result := CommandResult{
		Command: name + " " + joinArgs(args),
		Output:  string(output),
	}

	if err != nil {
		result.Error = err.Error()
	}

	return result
}

func joinArgs(args []string) string {
	var buf bytes.Buffer
	for i, arg := range args {
		if i > 0 {
			buf.WriteString(" ")
		}
		buf.WriteString(arg)
	}
	return buf.String()
}
