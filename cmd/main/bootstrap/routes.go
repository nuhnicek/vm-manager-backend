package bootstrap

import (
	"vm-manager-backend/internal/core/audit"
	"vm-manager-backend/internal/core/middleware"
	"vm-manager-backend/internal/delivery/handlers"
	auditHandlers "vm-manager-backend/internal/delivery/handlers/audit"
	"vm-manager-backend/internal/delivery/handlers/auth"
	classHandlers "vm-manager-backend/internal/delivery/handlers/classes"
	"vm-manager-backend/internal/delivery/handlers/labs"
	"vm-manager-backend/internal/delivery/handlers/projects"
	"vm-manager-backend/internal/delivery/handlers/teacher"
	"vm-manager-backend/internal/delivery/handlers/vms"
	"vm-manager-backend/internal/delivery/handlers/vms/network"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
)

func RegisterRouter(router *gin.Engine, conn types.Conn) {
	middleware.ConfigureOriginsFromEnv()
	router.Use(middleware.CORS())

	// API Documentation & OpenAPI Specification
	router.GET("/docs", handlers.ServeSwaggerUI())
	router.GET("/openapi.yaml", handlers.ServeOpenAPIYAML())
	router.GET("/openapi.json", handlers.ServeOpenAPIJSON())

	// Everything below is recorded in the audit log where relevant (see core/audit).
	auditSink := audit.NewMongoSink(conn.Mongo)
	public := router.Group("", audit.Middleware(auditSink))
	authed := router.Group("", middleware.Auth(conn), audit.Middleware(auditSink))

	authed.GET("/ping", handlers.Main(conn))
	public.POST("/auth/login", auth.Login(conn))
	authed.POST("/auth/logout", auth.Logout(conn))
	authed.GET("/nodes", vms.ListNodes(conn))
	authed.GET("/vms", vms.List(conn))
	authed.GET("/vms/templates", vms.ListTemplates(conn))
	authed.POST("/vms/create", vms.CreateFromTemplate(conn))
	authed.POST("/vms/start", vms.Start(conn))
	authed.POST("/vms/stop", vms.Stop(conn))
	authed.POST("/vms/delete", vms.Delete(conn))
	authed.POST("/vms/network/create", network.CreateNetwork(conn))
	authed.POST("/vms/network/disconnect", network.DisconnectNetwork(conn))
	authed.POST("/vms/network/remove", network.RemoveNetwork(conn))
	authed.POST("/vms/network/delete", network.RemoveNetwork(conn))
	authed.POST("/vms/network/add-nic", network.AddNIC(conn))
	authed.POST("/vms/network/lab-connect", network.ConnectLabNetwork(conn))
	authed.POST("/vms/network/lab-disconnect", network.DisconnectLabNetwork(conn))
	authed.GET("/vms/console/ws", vms.ConsoleWS(conn))
	authed.GET("/vms/console/vnc", vms.VNCWS(conn))
	authed.POST("/vms/console/external", vms.StartExternalVNC(conn))
	authed.GET("/vms/console/external/file", vms.DownloadVNCProfile(conn))
	authed.DELETE("/vms/console/external/:vmid", vms.StopExternalVNC(conn))
	authed.GET("/vms/console/clipboard", vms.GetConsoleClipboard(conn))
	authed.POST("/vms/console/clipboard", vms.SetConsoleClipboard(conn))
	authed.POST("/vms/:id/project", projects.AssignVM(conn))
	authed.POST("/vms/ip", vms.SetIP(conn))
	authed.GET("/catalog", vms.ListCatalog(conn))
	authed.POST("/catalog/deploy", vms.DeployCatalog(conn))

	authed.GET("/projects", projects.List(conn))
	authed.POST("/projects", projects.Create(conn))
	authed.PUT("/projects/:id", projects.Update(conn))
	authed.DELETE("/projects/:id", projects.Delete(conn))
	authed.POST("/projects/:id/vms", projects.AddVM(conn))
	authed.DELETE("/projects/:id/vms/:vmid", projects.RemoveVM(conn))

	authed.GET("/labs/templates", labs.ListTemplates(conn))
	authed.GET("/labs/templates/:id", labs.GetTemplate(conn))
	authed.POST("/labs/templates", middleware.RequireTeacher(conn), labs.CreateTemplate(conn))
	authed.PUT("/labs/templates/:id", middleware.RequireTeacher(conn), labs.UpdateTemplate(conn))
	authed.DELETE("/labs/templates/:id", middleware.RequireTeacher(conn), labs.DeleteTemplate(conn))

	authed.POST("/labs/deploy", labs.DeployLab(conn))
	authed.GET("/labs/instances", labs.ListInstances(conn))
	authed.POST("/labs/instances/:id/start", labs.StartInstance(conn))
	authed.POST("/labs/instances/:id/stop", labs.StopInstance(conn))
	authed.DELETE("/labs/instances/:id", labs.DeleteInstance(conn))
	authed.PUT("/labs/instances/:id/schedule", middleware.RequireTeacher(conn), labs.SetSchedule(conn))

	authed.GET("/teacher/students", middleware.RequireTeacher(conn), teacher.ListStudents(conn))
	authed.POST("/teacher/students", middleware.RequireTeacher(conn), teacher.CreateStudent(conn))
	authed.DELETE("/teacher/students/:id", middleware.RequireTeacher(conn), teacher.DeleteStudent(conn))
	authed.POST("/teacher/students/:id/reset-password", middleware.RequireTeacher(conn), teacher.ResetStudentPassword(conn))
	authed.GET("/teacher/vms", middleware.RequireTeacher(conn), teacher.ListAllVMs(conn))
	authed.POST("/teacher/vms/bulk-action", middleware.RequireTeacher(conn), teacher.BulkAction(conn))

	authed.POST("/vms/templates/convert", middleware.RequireTeacher(conn), vms.ConvertVMToTemplate(conn))
	authed.POST("/vms/templates/clone-as-template", middleware.RequireTeacher(conn), vms.CloneVMAsTemplate(conn))

	authed.GET("/teacher/audit", middleware.RequireTeacher(conn), auditHandlers.List(conn))

	authed.GET("/teacher/classes", middleware.RequireTeacher(conn), classHandlers.List(conn))
	authed.POST("/teacher/classes", middleware.RequireTeacher(conn), classHandlers.Create(conn))
	authed.PUT("/teacher/classes/:id", middleware.RequireTeacher(conn), classHandlers.Rename(conn))
	authed.DELETE("/teacher/classes/:id", middleware.RequireTeacher(conn), classHandlers.Delete(conn))
	authed.POST("/teacher/classes/:id/students", middleware.RequireTeacher(conn), classHandlers.AddStudents(conn))
	authed.DELETE("/teacher/classes/:id/students/:uuid", middleware.RequireTeacher(conn), classHandlers.RemoveStudent(conn))
	authed.POST("/teacher/classes/:id/import", middleware.RequireTeacher(conn), classHandlers.Import(conn))

	authed.GET("/teacher/nodes", middleware.RequireTeacher(conn), teacher.ListNodes(conn))
	authed.POST("/teacher/nodes", middleware.RequireTeacher(conn), teacher.RegisterNode(conn))
	authed.DELETE("/teacher/nodes/:id", middleware.RequireTeacher(conn), teacher.RemoveNode(conn))
	authed.POST("/teacher/nodes/refresh", middleware.RequireTeacher(conn), teacher.RefreshNodes(conn))
}
