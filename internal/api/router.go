package api

import (
	"net/http"
	"path/filepath"

	"wordpress-platform/internal/config"
	"wordpress-platform/internal/service"

	"github.com/gin-gonic/gin"
)

func NewRouter() *gin.Engine {
	r := gin.Default()

	// 页面和 API 由同一个后端服务托管，当前阶段不引入单独前端构建工具。
	r.GET("/", showDashboard)
	r.GET("/settings", getSettings)
	r.PUT("/settings", updateSettings)
	r.POST("/blogs", createBlog)
	r.GET("/blogs", listBlogs)
	r.GET("/blogs/:blogId/status", getBlogStatus)
	r.DELETE("/blogs/:blogId", deleteBlog)
	r.POST("/blogs/:blogId/start", startBlog)
	r.POST("/blogs/:blogId/database/export", exportDatabase)
	r.POST("/blogs/:blogId/database/import", importDatabase)
	r.POST("/blogs/:blogId/database/import/upload", importDatabaseUpload)
	r.POST("/blogs/:blogId/backup/export", exportFullBackup)
	r.POST("/blogs/:blogId/backup/import", importFullBackup)
	r.POST("/blogs/:blogId/backup/import/upload", importFullBackupUpload)
	r.GET("/backups/:fileName", downloadBackup)
	r.HEAD("/backups/:fileName", downloadBackup)
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	return r
}

func showDashboard(c *gin.Context) {
	c.File(filepath.Join("web", "index.html"))
}

func getSettings(c *gin.Context) {
	c.JSON(http.StatusOK, config.EffectiveSettings())
}

func updateSettings(c *gin.Context) {
	var req config.Settings

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid json",
		})
		return
	}

	settings, err := config.SaveSettings(req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to save settings: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, settings)
}

func createBlog(c *gin.Context) {
	var req service.CreateBlogRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid json",
		})
		return
	}

	resp, appErr := service.CreateBlog(req)
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func listBlogs(c *gin.Context) {
	resp, appErr := service.ListBlogs()
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func getBlogStatus(c *gin.Context) {
	resp, statusCode, appErr := service.GetBlogStatus(c.Param("blogId"))
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(statusCode, resp)
}

func deleteBlog(c *gin.Context) {
	resp, appErr := service.DeleteBlog(
		c.Param("blogId"),
		c.DefaultQuery("deleteData", "false"),
	)
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func startBlog(c *gin.Context) {
	resp, appErr := service.StartBlog(c.Param("blogId"))
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func exportDatabase(c *gin.Context) {
	resp, appErr := service.ExportDatabase(c.Param("blogId"))
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func importDatabase(c *gin.Context) {
	var req service.DatabaseImportRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid json",
		})
		return
	}

	resp, appErr := service.ImportDatabase(c.Param("blogId"), req)
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func importDatabaseUpload(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "file is required",
		})
		return
	}

	resp, appErr := service.ImportUploadedDatabase(c.Param("blogId"), fileHeader)
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func exportFullBackup(c *gin.Context) {
	resp, appErr := service.ExportFullBackup(c.Param("blogId"))
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func importFullBackup(c *gin.Context) {
	var req service.FullBackupImportRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid json",
		})
		return
	}

	resp, appErr := service.ImportFullBackup(c.Param("blogId"), req)
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func importFullBackupUpload(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "file is required",
		})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "failed to open uploaded file",
		})
		return
	}
	defer file.Close()

	resp, appErr := service.ImportUploadedFullBackup(c.Param("blogId"), fileHeader.Filename, file)
	if appErr != nil {
		writeAppError(c, appErr)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func downloadBackup(c *gin.Context) {
	path, err := service.BackupFileForDownload(c.Param("fileName"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.FileAttachment(path, c.Param("fileName"))
}

func writeAppError(c *gin.Context, err *service.AppError) {
	// service 层负责决定 HTTP 状态码和错误内容，API 层只统一序列化。
	body := gin.H{"error": err.Message}
	if err.Results != nil {
		body["results"] = err.Results
	}
	if err.Result != nil {
		body["result"] = err.Result
	}

	c.JSON(err.Status, body)
}
