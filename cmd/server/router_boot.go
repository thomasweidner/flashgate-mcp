package main

import (
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/initialize"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/ping"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func createRouter(serverName string, serverVersion string, toolRegistry *tools.Registry) *router.Router {
	return createRouterForRevisions(serverName, serverVersion, toolRegistry, revision.ProductionPolicy())
}

func createRouterForRevisions(serverName, serverVersion string, toolRegistry *tools.Registry, revisions revision.Policy) *router.Router {
	var instructions func(handlers.Context) (string, *protocol.Error)
	var discoveryInstructions func(handlers.Context) (string, bool, *protocol.Error)
	if toolRegistry.IsCatalog() {
		instructions = toolRegistry.Instructions
		discoveryInstructions = toolRegistry.DiscoveryInstructions
	}
	mcpRouter := router.NewWithInstructions(serverName, serverVersion, revisions, discoveryInstructions)
	mcpRouter.Register(initialize.NewWithInstructions(serverName, serverVersion, instructions))
	mcpRouter.Register(ping.Handler{})
	mcpRouter.Register(tools.NewListHandler(toolRegistry))
	mcpRouter.Register(tools.NewCallHandler(toolRegistry))

	return mcpRouter
}
