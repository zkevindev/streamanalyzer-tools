package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"streamanalyzer/internal/simulator/history"
)

// RunHistory is the simulator history port used by HTTP. Storage owns record
// identity, validation and retention; the handler owns HTTP and JSON framing.
type RunHistory interface {
	List(summary bool) ([]history.Record, error)
	Save(history.Record) (history.Record, error)
}

func RegisterSimulatorHistoryRoutes(r *gin.Engine, store RunHistory) {
	r.GET("/api/simulators/runs", localDiagnostics, func(c *gin.Context) {
		records, err := store.List(c.Query("summary") == "1")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "无法读取模拟器记录"})
			return
		}
		c.JSON(http.StatusOK, records)
	})
	r.POST("/api/simulators/runs", localDiagnostics, func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, history.MaxRecordBytes)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		var input history.Record
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
			c.JSON(http.StatusBadRequest, gin.H{"error": "模拟器记录格式无效"})
			return
		}
		saved, err := store.Save(input)
		switch {
		case errors.Is(err, history.ErrInvalidRecord):
			c.JSON(http.StatusBadRequest, gin.H{"error": "模拟器记录格式无效"})
		case err != nil:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "无法保存模拟器记录"})
		default:
			c.JSON(http.StatusOK, saved)
		}
	})
}
