package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

func CreateBlog(req CreateBlogRequest) (BlogResponse, *AppError) {
	if err := ValidateCreateBlogRequest(req); err != nil {
		return BlogResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	if req.WordPressSize == "" {
		req.WordPressSize = "5Gi"
	}
	if req.MariaDBSize == "" {
		req.MariaDBSize = "5Gi"
	}

	namespace := "blog-" + req.BlogID
	releaseName := "wordpress-" + req.BlogID
	valuesFile := filepath.Join("generated", req.BlogID+"-values.yaml")

	if err := os.MkdirAll("generated", 0755); err != nil {
		return BlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create generated directory"}
	}

	if err := generateValuesFile(req, valuesFile); err != nil {
		return BlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to generate values.yaml: " + err.Error()}
	}

	var results []CommandResult

	// 用 dry-run 生成 namespace YAML，再通过 stdin apply；这样重复创建同名博客时 namespace 操作是幂等的。
	result := runCommand(
		"kubectl",
		"create", "namespace", namespace,
		"--dry-run=client",
		"-o", "yaml",
	)

	results = append(results, result)

	if result.Error != "" {
		return BlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to generate namespace yaml", Results: results}
	}

	applyResult := runCommandWithStdin(
		result.Output,
		"kubectl",
		"apply",
		"-f", "-",
	)

	results = append(results, applyResult)

	if applyResult.Error != "" {
		return BlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create namespace", Results: results}
	}

	helmResult := runCommand(
		"helm",
		"upgrade", "--install", releaseName,
		"oci://registry-1.docker.io/bitnamicharts/wordpress",
		"-n", namespace,
		"-f", valuesFile,
	)

	results = append(results, helmResult)

	if helmResult.Error != "" {
		return BlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to deploy wordpress", Results: results}
	}

	access := GetAccessInfo(namespace, releaseName)

	return BlogResponse{
		BlogID:      req.BlogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		ValuesFile:  valuesFile,
		Access:      access,
		Results:     results,
	}, nil
}

func ListBlogs() (ListBlogsResponse, *AppError) {
	// 当前没有数据库，暂时把所有 blog- 前缀 namespace 视为平台管理的博客实例。
	namespaceResult := runCommand(
		"kubectl",
		"get",
		"namespace",
		"-o",
		"json",
	)

	if namespaceResult.Error != "" {
		return ListBlogsResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to list namespaces", Result: &namespaceResult}
	}

	var namespaceList KubeNamespaceList

	if err := json.Unmarshal([]byte(namespaceResult.Output), &namespaceList); err != nil {
		return ListBlogsResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to parse namespace json: " + err.Error()}
	}

	var blogs []BlogListItem

	for _, item := range namespaceList.Items {
		namespace := item.Metadata.Name

		if !strings.HasPrefix(namespace, "blog-") {
			continue
		}

		blogID := strings.TrimPrefix(namespace, "blog-")
		releaseName := "wordpress-" + blogID

		helmStatus := runCommand(
			"helm",
			"status",
			releaseName,
			"-n",
			namespace,
		)

		runtime := GetBlogRuntime(namespace, releaseName)
		access := AccessInfo{
			Mode:          accessMode(),
			ServiceName:   releaseName,
			AccessCommand: accessCommand(namespace, releaseName),
			TunnelCommand: tunnelCommand(namespace, releaseName),
		}
		if runtime.Ready {
			// 只有 Pod Ready 后才启动 minikube service 隧道，否则会得到不可访问的 URL。
			access = GetAccessInfo(namespace, releaseName)
		} else {
			access.Error = "blog is not ready"
		}

		blogs = append(blogs, BlogListItem{
			BlogID:       blogID,
			Namespace:    namespace,
			ReleaseName:  releaseName,
			HelmDeployed: helmStatus.Error == "",
			Runtime:      runtime,
			Access:       access,
		})
	}

	return ListBlogsResponse{
		Count: len(blogs),
		Blogs: blogs,
	}, nil
}

func GetBlogStatus(blogID string) (BlogStatusResponse, int, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return BlogStatusResponse{}, 0, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID

	helmStatus := runCommand(
		"helm",
		"status",
		releaseName,
		"-n",
		namespace,
	)

	pods := runCommand(
		"kubectl",
		"get",
		"pods",
		"-n",
		namespace,
		"-o",
		"wide",
	)

	pvcs := runCommand(
		"kubectl",
		"get",
		"pvc",
		"-n",
		namespace,
	)

	services := runCommand(
		"kubectl",
		"get",
		"svc",
		"-n",
		namespace,
	)

	results := []CommandResult{
		helmStatus,
		pods,
		pvcs,
		services,
	}

	statusCode := http.StatusOK
	if helmStatus.Error != "" {
		statusCode = http.StatusNotFound
	}

	access := GetAccessInfo(namespace, releaseName)

	return BlogStatusResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		HelmStatus:  helmStatus,
		Pods:        pods,
		PVCs:        pvcs,
		Services:    services,
		Access:      access,
		Results:     results,
	}, statusCode, nil
}

func DeleteBlog(blogID string, deleteData string) (DeleteBlogResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return DeleteBlogResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID

	var results []CommandResult

	if deleteData == "true" {
		// 危险路径：删除 namespace 会连同 PVC 一起删除，只有显式 deleteData=true 才进入这里。
		deleteNamespaceResult := runCommand(
			"kubectl",
			"delete",
			"namespace",
			namespace,
		)

		results = append(results, deleteNamespaceResult)

		if deleteNamespaceResult.Error != "" {
			return DeleteBlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to delete namespace", Results: results}
		}

		return DeleteBlogResponse{
			BlogID:      blogID,
			Namespace:   namespace,
			ReleaseName: releaseName,
			DeleteData:  true,
			Message:     "blog and data are being deleted",
			Results:     results,
		}, nil
	}

	// 默认安全路径：只把工作负载缩容到 0，保留 namespace、Helm release 和 PVC 数据。
	scaleWordPressResult := runCommand(
		"kubectl",
		"scale",
		"deployment",
		releaseName,
		"-n",
		namespace,
		"--replicas=0",
	)

	results = append(results, scaleWordPressResult)

	scaleMariaDBResult := runCommand(
		"kubectl",
		"scale",
		"statefulset",
		releaseName+"-mariadb",
		"-n",
		namespace,
		"--replicas=0",
	)

	results = append(results, scaleMariaDBResult)

	if scaleWordPressResult.Error != "" || scaleMariaDBResult.Error != "" {
		return DeleteBlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to stop blog", Results: results}
	}

	return DeleteBlogResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		DeleteData:  false,
		Message:     "blog stopped, data is preserved",
		Results:     results,
	}, nil
}

func StartBlog(blogID string) (StartBlogResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return StartBlogResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID

	var results []CommandResult

	checkNamespaceResult := runCommand(
		"kubectl",
		"get",
		"namespace",
		namespace,
	)

	results = append(results, checkNamespaceResult)

	if checkNamespaceResult.Error != "" {
		return StartBlogResponse{}, &AppError{Status: http.StatusNotFound, Message: "namespace not found, the blog may have been deleted with deleteData=true", Results: results}
	}

	// WordPress 依赖数据库，所以恢复时先启动 MariaDB，再启动 WordPress。
	scaleMariaDBResult := runCommand(
		"kubectl",
		"scale",
		"statefulset",
		releaseName+"-mariadb",
		"-n",
		namespace,
		"--replicas=1",
	)

	results = append(results, scaleMariaDBResult)

	if scaleMariaDBResult.Error != "" {
		return StartBlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to start mariadb", Results: results}
	}

	waitMariaDBResult := runCommand(
		"kubectl",
		"rollout",
		"status",
		"statefulset/"+releaseName+"-mariadb",
		"-n",
		namespace,
		"--timeout=180s",
	)

	results = append(results, waitMariaDBResult)

	if waitMariaDBResult.Error != "" {
		return StartBlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "mariadb did not become ready in time", Results: results}
	}

	scaleWordPressResult := runCommand(
		"kubectl",
		"scale",
		"deployment",
		releaseName,
		"-n",
		namespace,
		"--replicas=1",
	)

	results = append(results, scaleWordPressResult)

	if scaleWordPressResult.Error != "" {
		return StartBlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to start wordpress", Results: results}
	}

	waitWordPressResult := runCommand(
		"kubectl",
		"rollout",
		"status",
		"deployment/"+releaseName,
		"-n",
		namespace,
		"--timeout=180s",
	)

	results = append(results, waitWordPressResult)

	if waitWordPressResult.Error != "" {
		return StartBlogResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "wordpress did not become ready in time", Results: results}
	}

	access := GetAccessInfo(namespace, releaseName)

	return StartBlogResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		Message:     "blog started successfully",
		Access:      access,
		Results:     results,
	}, nil
}

func ValidateCreateBlogRequest(req CreateBlogRequest) error {
	if err := ValidateBlogID(req.BlogID); err != nil {
		return err
	}
	if req.BlogName == "" {
		return fmt.Errorf("blogName is required")
	}
	if req.AdminUsername == "" {
		return fmt.Errorf("adminUsername is required")
	}
	if req.AdminPassword == "" {
		return fmt.Errorf("adminPassword is required")
	}
	if req.AdminEmail == "" {
		return fmt.Errorf("adminEmail is required")
	}

	return nil
}

func ValidateBlogID(blogID string) error {
	if blogID == "" {
		return fmt.Errorf("blogId is required")
	}

	matched, _ := regexp.MatchString(`^[a-z0-9-]+$`, blogID)
	if !matched {
		return fmt.Errorf("blogId can only contain lowercase letters, numbers, and hyphens")
	}

	return nil
}

func generateValuesFile(req CreateBlogRequest, path string) error {
	values := map[string]any{
		"wordpressUsername": req.AdminUsername,
		"wordpressPassword": req.AdminPassword,
		"wordpressEmail":    req.AdminEmail,
		"wordpressBlogName": req.BlogName,
		"service":           serviceValues(),
		"ingress":           ingressValues(req.BlogID),
		"persistence": map[string]any{
			"enabled": true,
			"size":    req.WordPressSize,
		},
		"mariadb": map[string]any{
			"enabled": true,
			"auth": map[string]any{
				"rootPassword": "rootpass-" + req.BlogID,
				"database":     "wordpress",
				"username":     "wordpress",
				"password":     "wordpresspass-" + req.BlogID,
			},
			"primary": map[string]any{
				"persistence": map[string]any{
					"enabled": true,
					"size":    req.MariaDBSize,
				},
			},
		},
	}

	if hostname := wordpressHostname(req.BlogID); hostname != "" {
		values["wordpressHost"] = hostname
	}

	data, err := yaml.Marshal(values)
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0600)
}
