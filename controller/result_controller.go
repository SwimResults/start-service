package controller

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/service-core/security"
	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/service"
)

func resultController() {
	security.Route(router, "POST", "/result/import", security.PermissionAdmin, importResult)
}

func importResult(c *gin.Context) {
	var request dto.ImportResultRequestDto
	if err := c.BindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	result, r, err := service.ImportResult(request.Start, request.Result)
	if err != nil {
		fmt.Println(err)
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrStartNotFound) {
			status = http.StatusNotFound
		}
		c.IndentedJSON(status, gin.H{"message": err.Error()})
		return
	}

	if r {
		c.IndentedJSON(http.StatusCreated, result)
	} else {
		c.IndentedJSON(http.StatusOK, result)
	}

}
