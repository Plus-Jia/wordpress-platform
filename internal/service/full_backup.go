package service

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	fullBackupSuffix = ".wpbackup.tar.gz"
	databaseEntry    = "database.sql.gz"
	uploadsEntry     = "uploads.tar.gz"
	manifestEntry    = "manifest.json"
)

func ExportFullBackup(blogID string) (FullBackupResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return FullBackupResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return FullBackupResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create backups directory"}
	}

	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID
	timestamp := time.Now().Format("20060102-150405")
	baseName := blogID + "-" + timestamp
	databaseFile := filepath.Join(backupDir, baseName+"-database.sql.gz")
	uploadsFile := filepath.Join(backupDir, baseName+"-uploads.tar.gz")
	backupFile := filepath.Join(backupDir, baseName+fullBackupSuffix)

	var results []CommandResult

	dbResult, appErr := exportDatabaseToFile(blogID, databaseFile)
	results = append(results, dbResult.Results...)
	if appErr != nil {
		appErr.Results = results
		return FullBackupResponse{}, appErr
	}

	uploadsResults, appErr := exportUploadsToFile(namespace, releaseName, uploadsFile, baseName)
	results = append(results, uploadsResults...)
	if appErr != nil {
		appErr.Results = results
		return FullBackupResponse{}, appErr
	}

	manifest := FullBackupManifest{
		Version:      1,
		SourceBlogID: blogID,
		CreatedAt:    time.Now().Format(time.RFC3339),
		DatabaseFile: databaseEntry,
		UploadsFile:  uploadsEntry,
		Components:   []string{"database", "uploads"},
	}

	if err := createFullBackupArchive(backupFile, manifest, databaseFile, uploadsFile); err != nil {
		return FullBackupResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create full backup archive: " + err.Error(), Results: results}
	}

	return FullBackupResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		BackupFile:  backupFile,
		DownloadURL: "/backups/" + filepath.Base(backupFile),
		Components:  manifest.Components,
		Message:     "full backup exported successfully",
		Results:     results,
	}, nil
}

func ImportFullBackup(blogID string, req FullBackupImportRequest) (FullBackupImportResponse, *AppError) {
	if req.BackupFile == "" {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "backupFile is required"}
	}

	backupFile, err := resolveBackupFile(req.BackupFile)
	if err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	return importFullBackupFromFile(blogID, backupFile)
}

func ImportUploadedFullBackup(blogID string, fileName string, reader io.Reader) (FullBackupImportResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if !strings.HasSuffix(fileName, fullBackupSuffix) {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "file must be a " + fullBackupSuffix + " backup"}
	}
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create backups directory"}
	}

	backupFile := filepath.Join(
		backupDir,
		"upload-full-"+blogID+"-"+time.Now().Format("20060102-150405")+"-"+safeBackupFileName(fileName),
	)

	dst, err := os.OpenFile(backupFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to save uploaded full backup: " + err.Error()}
	}
	defer dst.Close()

	if _, err := io.Copy(dst, reader); err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to write uploaded full backup: " + err.Error()}
	}

	return importFullBackupFromFile(blogID, backupFile)
}

func importFullBackupFromFile(blogID string, backupFile string) (FullBackupImportResponse, *AppError) {
	if err := ValidateBlogID(blogID); err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: err.Error()}
	}

	extractDir, err := os.MkdirTemp("", "wordpress-full-backup-*")
	if err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusInternalServerError, Message: "failed to create temp directory: " + err.Error()}
	}
	defer os.RemoveAll(extractDir)

	manifest, err := extractFullBackupArchive(backupFile, extractDir)
	if err != nil {
		return FullBackupImportResponse{}, &AppError{Status: http.StatusBadRequest, Message: "failed to read full backup archive: " + err.Error()}
	}

	databaseFile := filepath.Join(extractDir, manifest.DatabaseFile)
	uploadsFile := filepath.Join(extractDir, manifest.UploadsFile)

	dbResp, appErr := importDatabaseFromFile(blogID, databaseFile)
	if appErr != nil {
		return FullBackupImportResponse{}, &AppError{Status: appErr.Status, Message: appErr.Message, Results: appErr.Results}
	}

	namespace := "blog-" + blogID
	releaseName := "wordpress-" + blogID
	var results []CommandResult
	results = append(results, dbResp.Results...)

	uploadsResults, appErr := importUploadsFromFile(namespace, releaseName, uploadsFile)
	results = append(results, uploadsResults...)
	if appErr != nil {
		appErr.Results = results
		return FullBackupImportResponse{}, appErr
	}

	return FullBackupImportResponse{
		BlogID:      blogID,
		Namespace:   namespace,
		ReleaseName: releaseName,
		BackupFile:  backupFile,
		Access:      dbResp.Access,
		Components:  manifest.Components,
		Message:     "full backup imported successfully",
		Results:     results,
	}, nil
}

func exportUploadsToFile(namespace string, releaseName string, uploadsFile string, baseName string) ([]CommandResult, *AppError) {
	wordpressPodResult := getWordPressPod(namespace, releaseName)
	results := []CommandResult{wordpressPodResult}
	if wordpressPodResult.Error != "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "failed to find wordpress pod"}
	}

	wordpressPod := strings.TrimSpace(wordpressPodResult.Output)
	if wordpressPod == "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "wordpress pod is empty"}
	}

	remoteFile := "/tmp/" + baseName + "-uploads.tar.gz"
	tarCommand := fmt.Sprintf(
		`mkdir -p /bitnami/wordpress/wp-content/uploads; tar -czf %s -C /bitnami/wordpress/wp-content uploads`,
		remoteFile,
	)

	tarResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		wordpressPod,
		"--",
		"bash",
		"-c",
		tarCommand,
	)
	results = append(results, tarResult)
	if tarResult.Error != "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "failed to archive wordpress uploads"}
	}

	copyResult := runCommand(
		"kubectl",
		"cp",
		namespace+"/"+wordpressPod+":"+remoteFile,
		uploadsFile,
	)
	results = append(results, copyResult)
	if copyResult.Error != "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "failed to copy uploads backup to local backups directory"}
	}

	cleanupResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		wordpressPod,
		"--",
		"rm",
		"-f",
		remoteFile,
	)
	results = append(results, cleanupResult)

	return results, nil
}

func importUploadsFromFile(namespace string, releaseName string, uploadsFile string) ([]CommandResult, *AppError) {
	wordpressPodResult := getWordPressPod(namespace, releaseName)
	results := []CommandResult{wordpressPodResult}
	if wordpressPodResult.Error != "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "failed to find wordpress pod"}
	}

	wordpressPod := strings.TrimSpace(wordpressPodResult.Output)
	if wordpressPod == "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "wordpress pod is empty"}
	}

	remoteFile := "/tmp/" + filepath.Base(uploadsFile)
	copyResult := runCommand(
		"kubectl",
		"cp",
		uploadsFile,
		namespace+"/"+wordpressPod+":"+remoteFile,
	)
	results = append(results, copyResult)
	if copyResult.Error != "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "failed to copy uploads backup into wordpress pod"}
	}

	restoreCommand := fmt.Sprintf(
		`mkdir -p /bitnami/wordpress/wp-content; tar -xzf %s -C /bitnami/wordpress/wp-content; chown -R 1001:1001 /bitnami/wordpress/wp-content/uploads || true`,
		remoteFile,
	)

	restoreResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		wordpressPod,
		"--",
		"bash",
		"-c",
		restoreCommand,
	)
	results = append(results, restoreResult)
	if restoreResult.Error != "" {
		return results, &AppError{Status: http.StatusInternalServerError, Message: "failed to restore wordpress uploads"}
	}

	cleanupResult := runCommand(
		"kubectl",
		"exec",
		"-n",
		namespace,
		wordpressPod,
		"--",
		"rm",
		"-f",
		remoteFile,
	)
	results = append(results, cleanupResult)

	return results, nil
}

func getWordPressPod(namespace string, releaseName string) CommandResult {
	return runCommand(
		"kubectl",
		"get",
		"pod",
		"-n",
		namespace,
		"-l",
		"app.kubernetes.io/instance="+releaseName+",app.kubernetes.io/name=wordpress",
		"-o",
		"jsonpath={.items[0].metadata.name}",
	)
}

func createFullBackupArchive(backupFile string, manifest FullBackupManifest, databaseFile string, uploadsFile string) error {
	out, err := os.OpenFile(backupFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer out.Close()

	gz := gzip.NewWriter(out)
	defer gz.Close()

	tw := tar.NewWriter(gz)
	defer tw.Close()

	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}

	if err := addBytesToTar(tw, manifestEntry, manifestData); err != nil {
		return err
	}
	if err := addFileToTar(tw, databaseEntry, databaseFile); err != nil {
		return err
	}
	return addFileToTar(tw, uploadsEntry, uploadsFile)
}

func extractFullBackupArchive(backupFile string, destDir string) (FullBackupManifest, error) {
	in, err := os.Open(backupFile)
	if err != nil {
		return FullBackupManifest{}, err
	}
	defer in.Close()

	gz, err := gzip.NewReader(in)
	if err != nil {
		return FullBackupManifest{}, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var manifest FullBackupManifest

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return FullBackupManifest{}, err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}

		name := filepath.Clean(header.Name)
		if name != manifestEntry && name != databaseEntry && name != uploadsEntry {
			return FullBackupManifest{}, fmt.Errorf("unexpected file in backup archive: %s", header.Name)
		}

		target := filepath.Join(destDir, name)
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return FullBackupManifest{}, err
		}
		if _, err := io.Copy(out, tr); err != nil {
			_ = out.Close()
			return FullBackupManifest{}, err
		}
		if err := out.Close(); err != nil {
			return FullBackupManifest{}, err
		}
	}

	manifestData, err := os.ReadFile(filepath.Join(destDir, manifestEntry))
	if err != nil {
		return FullBackupManifest{}, err
	}
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return FullBackupManifest{}, err
	}
	if manifest.DatabaseFile != databaseEntry || manifest.UploadsFile != uploadsEntry {
		return FullBackupManifest{}, fmt.Errorf("invalid backup manifest")
	}

	return manifest, nil
}

func addBytesToTar(tw *tar.Writer, name string, data []byte) error {
	header := &tar.Header{
		Name: name,
		Mode: 0600,
		Size: int64(len(data)),
	}
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func addFileToTar(tw *tar.Writer, name string, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}

	header := &tar.Header{
		Name: name,
		Mode: 0600,
		Size: info.Size(),
	}
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	_, err = io.Copy(tw, file)
	return err
}
