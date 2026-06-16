package service

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const backupDir = "backups"

func ExportDatabase(blogID string) (DatabaseExportResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return DatabaseExportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	backupFile := filepath.Join(backupDir, blogID+"-"+time.Now().Format("20060102-150405")+".sql.gz")
	return exportDatabaseToFile(blogID, backupFile)
}

func exportDatabaseToFile(blogID string, backupFile string) (DatabaseExportResponse, *AppError) {
	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID
	mariadbPod := releaseName + "-mariadb-0"
	remoteFile := "/tmp/" + blogID + "-database.sql.gz"

	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return DatabaseExportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create backups directory"}
	}

	var results []CommandResult

	// 只备份 MariaDB 数据库，不包含 wp-content 里的图片、主题、插件文件。
	dumpCommand := fmt.Sprintf(
		`if command -v mariadb-dump >/dev/null 2>&1; then DUMP=mariadb-dump; else DUMP=mysqldump; fi; "$DUMP" -uroot -p'%s' wordpress | gzip -c > %s`,
		mariadbRootPassword(blogID),
		remoteFile,
	)

	dumpResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		mariadbPod,
		"--",
		"bash",
		"-c",
		dumpCommand,
	)

	results = append(results, dumpResult)
	if dumpResult.Error != "" {
		return DatabaseExportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to export database inside mariadb pod", Results: results}
	}

	copyResult := runCommand(
		"kubectl",
		"cp",
		namespace+"/"+mariadbPod+":"+remoteFile,
		backupFile,
	)

	results = append(results, copyResult)
	if copyResult.Error != "" {
		return DatabaseExportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to copy database backup to local backups directory", Results: results}
	}

	cleanupResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		mariadbPod,
		"--",
		"rm",
		"-f",
		remoteFile,
	)

	results = append(results, cleanupResult)

	return DatabaseExportResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		BackupFile:  backupFile,
		DownloadURL: "/backups/" + filepath.Base(backupFile),
		Message:     "database exported successfully",
		Results:     results,
	}, nil
}

func ImportDatabase(blogID string, req DatabaseImportRequest) (DatabaseImportResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if req.BackupFile == "" {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "backupFile is required"}
	}

	backupFile, err := resolveBackupFile(req.BackupFile)
	if err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	return importDatabaseFromFile(blogID, backupFile)
}

func importDatabaseFromFile(blogID string, backupFile string) (DatabaseImportResponse, *AppError) {
	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID
	mariadbPod := releaseName + "-mariadb-0"
	remoteFile := "/tmp/" + filepath.Base(backupFile)

	var results []CommandResult

	copyResult := runCommand(
		"kubectl",
		"cp",
		backupFile,
		namespace+"/"+mariadbPod+":"+remoteFile,
	)

	results = append(results, copyResult)
	if copyResult.Error != "" {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to copy database backup into mariadb pod", Results: results}
	}

	importCommand := fmt.Sprintf(
		`if command -v mariadb >/dev/null 2>&1; then MYSQL=mariadb; else MYSQL=mysql; fi; gunzip -c %s | "$MYSQL" -uroot -p'%s' wordpress`,
		remoteFile,
		mariadbRootPassword(blogID),
	)

	importResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		mariadbPod,
		"--",
		"bash",
		"-c",
		importCommand,
	)

	results = append(results, importResult)
	if importResult.Error != "" {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to import database into mariadb", Results: results}
	}

	access := GetAccessInfo(namespace, releaseName)
	if access.AccessURL != "" {
		updateURLResult := updateWordPressURL(namespace, mariadbPod, blogID, access.AccessURL)
		results = append(results, updateURLResult)
		if updateURLResult.Error != "" {
			return DatabaseImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "database imported, but failed to update wordpress site url", Results: results}
		}
	}

	cleanupResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		mariadbPod,
		"--",
		"rm",
		"-f",
		remoteFile,
	)

	results = append(results, cleanupResult)

	return DatabaseImportResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		BackupFile:  backupFile,
		Access:      access,
		Message:     "database imported successfully",
		Results:     results,
	}, nil
}

func ImportUploadedDatabase(blogID string, fileHeader *multipart.FileHeader) (DatabaseImportResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if fileHeader == nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "file is required"}
	}

	if !strings.HasSuffix(fileHeader.Filename, ".sql.gz") {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "file must be a .sql.gz backup"}
	}

	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create backups directory"}
	}

	src, err := fileHeader.Open()
	if err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "failed to open uploaded file: " + err.Error()}
	}
	defer src.Close()

	backupFile := filepath.Join(
		backupDir,
		"upload-"+blogID+"-"+time.Now().Format("20060102-150405")+"-"+safeBackupFileName(fileHeader.Filename),
	)

	dst, err := os.OpenFile(backupFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to save uploaded backup: " + err.Error()}
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return DatabaseImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to write uploaded backup: " + err.Error()}
	}

	return ImportDatabase(blogID, DatabaseImportRequest{BackupFile: backupFile})
}

func BackupFileForDownload(fileName string) (string, error) {
	return resolveBackupFile(filepath.Base(fileName))
}

func updateWordPressURL(namespace string, mariadbPod string, blogID string, accessURL string) CommandResult {
	escapedURL := strings.ReplaceAll(accessURL, "'", "''")
	sql := fmt.Sprintf(
		`UPDATE wp_options SET option_value='%s' WHERE option_name IN ('siteurl','home');`,
		escapedURL,
	)
	command := fmt.Sprintf(
		`if command -v mariadb >/dev/null 2>&1; then MYSQL=mariadb; else MYSQL=mysql; fi; "$MYSQL" -uroot -p'%s' wordpress -e "%s"`,
		mariadbRootPassword(blogID),
		sql,
	)

	return runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		mariadbPod,
		"--",
		"bash",
		"-c",
		command,
	)
}

func resolveBackupFile(value string) (string, error) {
	cleaned := filepath.Clean(value)
	if filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("backupFile must be inside backups directory")
	}

	if filepath.Dir(cleaned) == "." {
		cleaned = filepath.Join(backupDir, cleaned)
	}

	if !strings.HasPrefix(cleaned, backupDir+string(os.PathSeparator)) {
		return "", fmt.Errorf("backupFile must be inside backups directory")
	}
	if !isAllowedBackupFile(cleaned) {
		return "", fmt.Errorf("backupFile must be a .sql.gz or %s file", fullBackupSuffix)
	}

	if _, err := os.Stat(cleaned); err != nil {
		return "", fmt.Errorf("backupFile not found: %s", cleaned)
	}

	return cleaned, nil
}

func isAllowedBackupFile(value string) bool {
	return strings.HasSuffix(value, ".sql.gz") || strings.HasSuffix(value, fullBackupSuffix)
}

func mariadbRootPassword(blogID string) string {
	return "rootpass-" + blogID
}

func safeBackupFileName(value string) string {
	base := filepath.Base(value)
	var b strings.Builder
	for _, r := range base {
		if r >= 'a' && r <= 'z' ||
			r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' ||
			r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}

	if b.Len() == 0 {
		return "backup.sql.gz"
	}
	return b.String()
}
