package main

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"github.com/olawuwo-abideen/go-project/go-auth/controllers"
	"github.com/olawuwo-abideen/go-project/go-auth/initializers"
	"github.com/olawuwo-abideen/go-project/go-auth/middleware"

	_ "github.com/olawuwo-abideen/go-project/go-auth/docs"
)

// @title Go Auth API
// @version 1.0
// @description Signup, login and JWT authentication using Gin and GORM
// @host localhost:3000
// @BasePath /

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type "Bearer" then a space, then your token

func init() {
	initializers.LoadEnvVariables()
	initializers.ConnectToDB()
	initializers.SyncDatabase()
}

func main() {

	r := gin.Default()

	// Routes
	r.POST("/signup", controllers.Signup)
	r.POST("/login", controllers.Login)
	r.GET("/validate", middleware.RequireAuth, controllers.Validate)

	// Swagger route
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// Run server
	r.Run()
}
