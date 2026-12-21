package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// handlers implements the generated strict server over the application
// services. Each handler validates its input, calls one service and maps
// the result. Errors are returned unchanged; the strict server's response
// error handler turns them into problems.
//
// The generated code validates nothing, so the handlers check what the
// contract constrains: the {tool} path value, tool lists, enums in bodies
// and (in strictReveal) the reveal parameter.
type handlers struct {
	app *app.App
	// home is the home directory artio runs with; tools show their config
	// directories relative to it (displayDir).
	home string
}

var _ apidto.StrictServerInterface = (*handlers)(nil)

// toolID validates a {tool} path value or a tool list entry.
func toolID(t apidto.ToolID) (domain.ToolID, error) {
	return domain.ParseToolID(string(t))
}

// strictReveal accepts only reveal=true and reveal=false on the operations
// that take it. The generated binder already rejects values that are not
// booleans at all; it also takes every other strconv.ParseBool spelling
// ("1", "t", "TRUE"), and a parameter that shows secrets gets no spellings
// beyond the contract's.
func strictReveal(next apidto.StrictHandlerFunc, operationID string) apidto.StrictHandlerFunc {
	if operationID != "ListMcpServers" && operationID != "GetMcpServer" {
		return next
	}
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		for _, v := range r.URL.Query()["reveal"] {
			if v != "true" && v != "false" {
				return nil, fmt.Errorf("%w: reveal must be true or false", domain.ErrInvalidArgument)
			}
		}
		return next(ctx, w, r, req)
	}
}

func revealed(p *apidto.RevealParam) bool { return p != nil && *p }

// mcpServer maps a request body, rejecting an unknown transport or scope.
func mcpServer(s apidto.McpServer) (domain.MCPServer, error) {
	if s.Scope != nil && !s.Scope.Valid() {
		return domain.MCPServer{}, fmt.Errorf("%w: mcp server %q: unknown scope %q", domain.ErrInvalidArgument, s.Name, *s.Scope)
	}
	return apidto.MCPServerFromDTO(s)
}

// ListTools implements GET /tools.
func (h *handlers) ListTools(ctx context.Context, _ apidto.ListToolsRequestObject) (apidto.ListToolsResponseObject, error) {
	tools, err := h.app.Tools.List(ctx)
	if err != nil {
		return nil, err
	}
	return apidto.ListTools200JSONResponse(apidto.List(tools, func(t domain.Tool) apidto.Tool {
		return apidto.ToolToDTO(t, h.home)
	})), nil
}

// ListMarketplaces implements GET /tools/{tool}/marketplaces.
func (h *handlers) ListMarketplaces(ctx context.Context, req apidto.ListMarketplacesRequestObject) (apidto.ListMarketplacesResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	list, err := h.app.Marketplaces.List(ctx, id)
	if err != nil {
		return nil, err
	}
	return apidto.ListMarketplaces200JSONResponse(apidto.List(list, apidto.MarketplaceToDTO)), nil
}

// AddMarketplace implements POST /tools/{tool}/marketplaces.
func (h *handlers) AddMarketplace(ctx context.Context, req apidto.AddMarketplaceRequestObject) (apidto.AddMarketplaceResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	src, err := apidto.MarketplaceSourceFromDTO(req.Body.Source)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Marketplaces.Add(ctx, id, src)
	if err != nil {
		return nil, err
	}
	return apidto.AddMarketplace200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// SetMarketplaceSource implements PUT /tools/{tool}/marketplaces/{name}/source.
func (h *handlers) SetMarketplaceSource(ctx context.Context, req apidto.SetMarketplaceSourceRequestObject) (apidto.SetMarketplaceSourceResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	src, err := apidto.MarketplaceSourceFromDTO(req.Body.Source)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Marketplaces.SetSource(ctx, id, req.Name, src)
	if err != nil {
		return nil, err
	}
	return apidto.SetMarketplaceSource200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// RemoveMarketplace implements DELETE /tools/{tool}/marketplaces/{name}.
func (h *handlers) RemoveMarketplace(ctx context.Context, req apidto.RemoveMarketplaceRequestObject) (apidto.RemoveMarketplaceResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Marketplaces.Remove(ctx, id, req.Name)
	if err != nil {
		return nil, err
	}
	return apidto.RemoveMarketplace200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// UpdateMarketplace implements POST /tools/{tool}/marketplaces/{name}/update.
func (h *handlers) UpdateMarketplace(ctx context.Context, req apidto.UpdateMarketplaceRequestObject) (apidto.UpdateMarketplaceResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Marketplaces.Update(ctx, id, req.Name)
	if err != nil {
		return nil, err
	}
	return apidto.UpdateMarketplace200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// ListPlugins implements GET /tools/{tool}/plugins.
func (h *handlers) ListPlugins(ctx context.Context, req apidto.ListPluginsRequestObject) (apidto.ListPluginsResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	list, err := h.app.Plugins.List(ctx, id)
	if err != nil {
		return nil, err
	}
	return apidto.ListPlugins200JSONResponse(apidto.List(list, apidto.PluginToDTO)), nil
}

// ListPluginCatalog implements GET /tools/{tool}/plugins/catalog.
func (h *handlers) ListPluginCatalog(ctx context.Context, req apidto.ListPluginCatalogRequestObject) (apidto.ListPluginCatalogResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	list, err := h.app.Plugins.Catalog(ctx, id)
	if err != nil {
		return nil, err
	}
	return apidto.ListPluginCatalog200JSONResponse(apidto.List(list, apidto.CatalogEntryToDTO)), nil
}

// InstallPlugin implements POST /tools/{tool}/plugins.
func (h *handlers) InstallPlugin(ctx context.Context, req apidto.InstallPluginRequestObject) (apidto.InstallPluginResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	if req.Body.ID == "" {
		return nil, fmt.Errorf("%w: plugin id is empty", domain.ErrInvalidArgument)
	}
	res, err := h.app.Plugins.Install(ctx, id, req.Body.ID)
	if err != nil {
		return nil, err
	}
	return apidto.InstallPlugin200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// UninstallPlugin implements DELETE /tools/{tool}/plugins/{id}.
func (h *handlers) UninstallPlugin(ctx context.Context, req apidto.UninstallPluginRequestObject) (apidto.UninstallPluginResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Plugins.Uninstall(ctx, id, req.ID)
	if err != nil {
		return nil, err
	}
	return apidto.UninstallPlugin200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// EnablePlugin implements POST /tools/{tool}/plugins/{id}/enable.
func (h *handlers) EnablePlugin(ctx context.Context, req apidto.EnablePluginRequestObject) (apidto.EnablePluginResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Plugins.SetEnabled(ctx, id, req.ID, true)
	if err != nil {
		return nil, err
	}
	return apidto.EnablePlugin200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// DisablePlugin implements POST /tools/{tool}/plugins/{id}/disable.
func (h *handlers) DisablePlugin(ctx context.Context, req apidto.DisablePluginRequestObject) (apidto.DisablePluginResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Plugins.SetEnabled(ctx, id, req.ID, false)
	if err != nil {
		return nil, err
	}
	return apidto.DisablePlugin200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// UpdatePlugin implements POST /tools/{tool}/plugins/{id}/update.
func (h *handlers) UpdatePlugin(ctx context.Context, req apidto.UpdatePluginRequestObject) (apidto.UpdatePluginResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Plugins.Update(ctx, id, req.ID)
	if err != nil {
		return nil, err
	}
	return apidto.UpdatePlugin200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// ListSkills implements GET /tools/{tool}/skills.
func (h *handlers) ListSkills(ctx context.Context, req apidto.ListSkillsRequestObject) (apidto.ListSkillsResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	list, err := h.app.Skills.List(ctx, id)
	if err != nil {
		return nil, err
	}
	return apidto.ListSkills200JSONResponse(apidto.List(list, apidto.SkillToDTO)), nil
}

// GetSkill implements GET /tools/{tool}/skills/{name}.
func (h *handlers) GetSkill(ctx context.Context, req apidto.GetSkillRequestObject) (apidto.GetSkillResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	d, err := h.app.Skills.Get(ctx, id, req.Name)
	if err != nil {
		return nil, err
	}
	return apidto.GetSkill200JSONResponse(apidto.SkillDetailToDTO(d)), nil
}

// DeleteSkill implements DELETE /tools/{tool}/skills/{name}.
func (h *handlers) DeleteSkill(ctx context.Context, req apidto.DeleteSkillRequestObject) (apidto.DeleteSkillResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Skills.Delete(ctx, id, req.Name)
	if err != nil {
		return nil, err
	}
	return apidto.DeleteSkill200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// UpdateSkill implements POST /tools/{tool}/skills/{name}/update.
func (h *handlers) UpdateSkill(ctx context.Context, req apidto.UpdateSkillRequestObject) (apidto.UpdateSkillResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.Skills.Update(ctx, id, req.Name)
	if err != nil {
		return nil, err
	}
	return apidto.UpdateSkill200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// ListMcpServers implements GET /tools/{tool}/mcp-servers. The service masks
// env and header values unless reveal=true.
func (h *handlers) ListMcpServers(ctx context.Context, req apidto.ListMcpServersRequestObject) (apidto.ListMcpServersResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	list, err := h.app.MCP.List(ctx, id, revealed(req.Params.Reveal))
	if err != nil {
		return nil, err
	}
	return apidto.ListMcpServers200JSONResponse(apidto.List(list, apidto.MCPServerToDTO)), nil
}

// GetMcpServer implements GET /tools/{tool}/mcp-servers/{name}. The service
// masks env and header values unless reveal=true.
func (h *handlers) GetMcpServer(ctx context.Context, req apidto.GetMcpServerRequestObject) (apidto.GetMcpServerResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	srv, err := h.app.MCP.Get(ctx, id, req.Name, revealed(req.Params.Reveal))
	if err != nil {
		return nil, err
	}
	return apidto.GetMcpServer200JSONResponse(apidto.MCPServerToDTO(srv)), nil
}

// AddMcpServer implements POST /tools/{tool}/mcp-servers.
func (h *handlers) AddMcpServer(ctx context.Context, req apidto.AddMcpServerRequestObject) (apidto.AddMcpServerResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	srv, err := mcpServer(*req.Body)
	if err != nil {
		return nil, err
	}
	res, err := h.app.MCP.Add(ctx, id, srv)
	if err != nil {
		return nil, err
	}
	return apidto.AddMcpServer200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// UpdateMcpServer implements PUT /tools/{tool}/mcp-servers/{name}. The path
// names the server being replaced, so a body that omits the name means that
// server; a different body name is a rename, which is not supported, and is
// rejected rather than silently replacing another server.
func (h *handlers) UpdateMcpServer(ctx context.Context, req apidto.UpdateMcpServerRequestObject) (apidto.UpdateMcpServerResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	body := *req.Body
	switch body.Name {
	case "":
		body.Name = req.Name
	case req.Name:
	default:
		return nil, fmt.Errorf("%w: body name %q does not match the server %q in the path", domain.ErrInvalidArgument, body.Name, req.Name)
	}
	srv, err := mcpServer(body)
	if err != nil {
		return nil, err
	}
	res, err := h.app.MCP.Update(ctx, id, srv)
	if err != nil {
		return nil, err
	}
	return apidto.UpdateMcpServer200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// RemoveMcpServer implements DELETE /tools/{tool}/mcp-servers/{name}.
func (h *handlers) RemoveMcpServer(ctx context.Context, req apidto.RemoveMcpServerRequestObject) (apidto.RemoveMcpServerResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.MCP.Remove(ctx, id, req.Name)
	if err != nil {
		return nil, err
	}
	return apidto.RemoveMcpServer200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// EnableMcpServer implements POST /tools/{tool}/mcp-servers/{name}/enable.
func (h *handlers) EnableMcpServer(ctx context.Context, req apidto.EnableMcpServerRequestObject) (apidto.EnableMcpServerResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.MCP.SetEnabled(ctx, id, req.Name, true)
	if err != nil {
		return nil, err
	}
	return apidto.EnableMcpServer200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// DisableMcpServer implements POST /tools/{tool}/mcp-servers/{name}/disable.
func (h *handlers) DisableMcpServer(ctx context.Context, req apidto.DisableMcpServerRequestObject) (apidto.DisableMcpServerResponseObject, error) {
	id, err := toolID(req.Tool)
	if err != nil {
		return nil, err
	}
	res, err := h.app.MCP.SetEnabled(ctx, id, req.Name, false)
	if err != nil {
		return nil, err
	}
	return apidto.DisableMcpServer200JSONResponse(apidto.OpResultToDTO(res)), nil
}

// GetUpdates implements GET /updates: the cached report and whether it is stale.
func (h *handlers) GetUpdates(ctx context.Context, _ apidto.GetUpdatesRequestObject) (apidto.GetUpdatesResponseObject, error) {
	report, stale, err := h.app.Updates.Report(ctx)
	if err != nil {
		return nil, err
	}
	return apidto.GetUpdates200JSONResponse(apidto.UpdateReportToDTO(report, stale)), nil
}

// CheckUpdates implements POST /updates/check. An absent body or tool list
// checks every detected tool.
func (h *handlers) CheckUpdates(ctx context.Context, req apidto.CheckUpdatesRequestObject) (apidto.CheckUpdatesResponseObject, error) {
	var ids []domain.ToolID
	if req.Body != nil && req.Body.Tools != nil {
		for _, t := range *req.Body.Tools {
			id, err := toolID(t)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
	}
	report, err := h.app.Updates.Check(ctx, ids...)
	if err != nil {
		return nil, err
	}
	stale, err := h.app.Updates.Stale(ctx, report)
	if err != nil {
		return nil, err
	}
	return apidto.CheckUpdates200JSONResponse(apidto.UpdateReportToDTO(report, stale)), nil
}

// GetSettings implements GET /settings.
func (h *handlers) GetSettings(ctx context.Context, _ apidto.GetSettingsRequestObject) (apidto.GetSettingsResponseObject, error) {
	st, err := h.app.Settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	return apidto.GetSettings200JSONResponse(apidto.SettingsToDTO(st, h.app.Settings.Path())), nil
}

// PutSettings implements PUT /settings and answers with what was saved.
func (h *handlers) PutSettings(ctx context.Context, req apidto.PutSettingsRequestObject) (apidto.PutSettingsResponseObject, error) {
	st, err := apidto.SettingsFromDTO(*req.Body)
	if err != nil {
		return nil, err
	}
	if err := h.app.Settings.Put(ctx, st); err != nil {
		return nil, err
	}
	return apidto.PutSettings200JSONResponse(apidto.SettingsToDTO(st, h.app.Settings.Path())), nil
}
