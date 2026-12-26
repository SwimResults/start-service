package controller

import (
	"fmt"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/service-core/security"
	"github.com/swimresults/start-service/service"
	ginprometheus "github.com/zsais/go-gin-prometheus"
)

var router = gin.Default()

func Run() {
	port := os.Getenv("SR_START_PORT")

	if port == "" {
		fmt.Println("no application port given! Please set SR_START_PORT.")
		return
	}

	security.InitAuthMiddleware(&security.AuthMiddlewareConfig{
		ServiceKey:    os.Getenv("SR_SERVICE_KEY"),
		ExcludedPaths: []string{"/actuator"},
	})

	p := ginprometheus.NewWithConfig(ginprometheus.Config{
		Subsystem: "gin",
	})
	// count per route, not per requested address: otherwise the list grows with every id
	p.ReqCntURLLabelMappingFn = func(c *gin.Context) string { return c.FullPath() }
	p.Use(router)

	router.Use(security.AuthMiddleware())

	startController()
	heatController()
	disqualificationController()
	resultController()
	rankingController()
	registrationController()
	liveController()

	router.GET("/actuator", actuator)

	err := router.Run(":" + port)
	if err != nil {
		fmt.Println("Unable to start application on port " + port)
		return
	}
}

func actuator(c *gin.Context) {

	state := "OPERATIONAL"

	if !service.PingDatabase() {
		state = "DATABASE_DISCONNECTED"
	}
	c.String(http.StatusOK, state)
}
