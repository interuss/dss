// This file is auto-generated; do not change as any changes will be overwritten
package adminv1

import (
	"context"
	"encoding/json"
	"github.com/interuss/dss/pkg/api"
	"go.opentelemetry.io/otel"
	"net/http"
	"regexp"
)

type APIRouter struct {
	Routes         []*api.Route
	Implementation Implementation
	Authorizer     api.Authorizer
}

var tracer = otel.Tracer("adminv1.api")

// *adminv1.APIRouter (type defined above) implements the api.PartialRouter interface
func (s *APIRouter) MatchRoute(r *http.Request) (bool, *api.Route) {
	for _, route := range s.Routes {
		if route.Method == r.Method && route.Pattern.MatchString(r.URL.Path) {
			return true, route
		}
	}
	return false, nil
}

func (s *APIRouter) GetThisRaftNode(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req GetThisRaftNodeRequest
	var response GetThisRaftNodeResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.GetThisRaftNode(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) CreateRaftGroup(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req CreateRaftGroupRequest
	var response CreateRaftGroupResponseSet

	// Parse request body
	req.Body = new(CreateRaftGroupParameters)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.CreateRaftGroup(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response409 != nil {
		api.WriteJSON(w, 409, response.Response409)
		return
	}
	if response.Response503 != nil {
		api.WriteJSON(w, 503, response.Response503)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) GetRaftGroup(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req GetRaftGroupRequest
	var response GetRaftGroupResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.GetRaftGroup(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) CreateRaftGroupMember(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req CreateRaftGroupMemberRequest
	var response CreateRaftGroupMemberResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Parse request body
	req.Body = new(CreateRaftGroupMemberParameters)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.CreateRaftGroupMember(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response409 != nil {
		api.WriteJSON(w, 409, response.Response409)
		return
	}
	if response.Response412 != nil {
		api.WriteJSON(w, 412, response.Response412)
		return
	}
	if response.Response503 != nil {
		api.WriteJSON(w, 503, response.Response503)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) DeleteRaftGroupMember(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req DeleteRaftGroupMemberRequest
	var response DeleteRaftGroupMemberResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])
	req.NodeId = pathMatch[2]

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.DeleteRaftGroupMember(ctx, &req)

	// Write response to client
	if response.Response204 != nil {
		api.WriteJSON(w, 204, response.Response204)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response412 != nil {
		api.WriteJSON(w, 412, response.Response412)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) PutRaftGroupMemberLearner(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req PutRaftGroupMemberLearnerRequest
	var response PutRaftGroupMemberLearnerResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])
	req.NodeId = pathMatch[2]

	// Parse request body
	req.Body = new(RaftNodeLearner)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.PutRaftGroupMemberLearner(ctx, &req)

	// Write response to client
	if response.Response204 != nil {
		api.WriteJSON(w, 204, response.Response204)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response412 != nil {
		api.WriteJSON(w, 412, response.Response412)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) GetRaftGroupParameters(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req GetRaftGroupParametersRequest
	var response GetRaftGroupParametersResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.GetRaftGroupParameters(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) PutRaftGroupParameters(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req PutRaftGroupParametersRequest
	var response PutRaftGroupParametersResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Parse request body
	req.Body = new(RaftGroupParameters)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.PutRaftGroupParameters(ctx, &req)

	// Write response to client
	if response.Response204 != nil {
		api.WriteJSON(w, 204, response.Response204)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) GetEvictionState(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req GetEvictionStateRequest
	var response GetEvictionStateResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.GetEvictionState(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) PutEvictionConfig(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req PutEvictionConfigRequest
	var response PutEvictionConfigResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Parse request body
	req.Body = new(EvictionConfig)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.PutEvictionConfig(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) PutEvictionDisabled(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req PutEvictionDisabledRequest
	var response PutEvictionDisabledResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Parse request body
	req.Body = new(EvictionDisabled)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.PutEvictionDisabled(ctx, &req)

	// Write response to client
	if response.Response204 != nil {
		api.WriteJSON(w, 204, response.Response204)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func (s *APIRouter) CreateEvictionRun(exp *regexp.Regexp, w http.ResponseWriter, r *http.Request) {
	var req CreateEvictionRunRequest
	var response CreateEvictionRunResponseSet

	// Parse path parameters
	pathMatch := exp.FindStringSubmatch(r.URL.Path)
	req.GroupName = RaftGroupName(pathMatch[1])

	// Parse request body
	req.Body = new(EvictionRunParameters)
	defer r.Body.Close()
	req.BodyParseError = json.NewDecoder(r.Body).Decode(req.Body)

	// Call implementation
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response = s.Implementation.CreateEvictionRun(ctx, &req)

	// Write response to client
	if response.Response200 != nil {
		api.WriteJSON(w, 200, response.Response200)
		return
	}
	if response.Response400 != nil {
		api.WriteJSON(w, 400, response.Response400)
		return
	}
	if response.Response404 != nil {
		api.WriteJSON(w, 404, response.Response404)
		return
	}
	if response.Response500 != nil {
		api.WriteJSON(w, 500, response.Response500)
		return
	}
	api.WriteJSON(w, 500, api.InternalServerErrorBody{ErrorMessage: "Handler implementation did not set a response"})
}

func MakeAPIRouter(impl Implementation, auth api.Authorizer) *APIRouter {
	router := APIRouter{Implementation: impl, Authorizer: auth, Routes: make([]*api.Route, 12)}

	pattern := regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/this_node$")
	router.Routes[0] = &api.Route{Method: http.MethodGet, Pattern: pattern, Handler: router.GetThisRaftNode, Name: "adminv1.GetThisRaftNode", Path: "/admin/v1/raft/groups/{group_name}/this_node", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups$")
	router.Routes[1] = &api.Route{Method: http.MethodPost, Pattern: pattern, Handler: router.CreateRaftGroup, Name: "adminv1.CreateRaftGroup", Path: "/admin/v1/raft/groups", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)$")
	router.Routes[2] = &api.Route{Method: http.MethodGet, Pattern: pattern, Handler: router.GetRaftGroup, Name: "adminv1.GetRaftGroup", Path: "/admin/v1/raft/groups/{group_name}", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/members$")
	router.Routes[3] = &api.Route{Method: http.MethodPost, Pattern: pattern, Handler: router.CreateRaftGroupMember, Name: "adminv1.CreateRaftGroupMember", Path: "/admin/v1/raft/groups/{group_name}/members", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/members/(?P<node_id>[^/]*)$")
	router.Routes[4] = &api.Route{Method: http.MethodDelete, Pattern: pattern, Handler: router.DeleteRaftGroupMember, Name: "adminv1.DeleteRaftGroupMember", Path: "/admin/v1/raft/groups/{group_name}/members/{node_id}", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/members/(?P<node_id>[^/]*)/learner$")
	router.Routes[5] = &api.Route{Method: http.MethodPut, Pattern: pattern, Handler: router.PutRaftGroupMemberLearner, Name: "adminv1.PutRaftGroupMemberLearner", Path: "/admin/v1/raft/groups/{group_name}/members/{node_id}/learner", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/parameters$")
	router.Routes[6] = &api.Route{Method: http.MethodGet, Pattern: pattern, Handler: router.GetRaftGroupParameters, Name: "adminv1.GetRaftGroupParameters", Path: "/admin/v1/raft/groups/{group_name}/parameters", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/parameters$")
	router.Routes[7] = &api.Route{Method: http.MethodPut, Pattern: pattern, Handler: router.PutRaftGroupParameters, Name: "adminv1.PutRaftGroupParameters", Path: "/admin/v1/raft/groups/{group_name}/parameters", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/eviction$")
	router.Routes[8] = &api.Route{Method: http.MethodGet, Pattern: pattern, Handler: router.GetEvictionState, Name: "adminv1.GetEvictionState", Path: "/admin/v1/raft/groups/{group_name}/eviction", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/eviction/config$")
	router.Routes[9] = &api.Route{Method: http.MethodPut, Pattern: pattern, Handler: router.PutEvictionConfig, Name: "adminv1.PutEvictionConfig", Path: "/admin/v1/raft/groups/{group_name}/eviction/config", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/eviction/disabled$")
	router.Routes[10] = &api.Route{Method: http.MethodPut, Pattern: pattern, Handler: router.PutEvictionDisabled, Name: "adminv1.PutEvictionDisabled", Path: "/admin/v1/raft/groups/{group_name}/eviction/disabled", Tracer: tracer}

	pattern = regexp.MustCompile("^/admin/v1/raft/groups/(?P<group_name>[^/]*)/eviction/runs$")
	router.Routes[11] = &api.Route{Method: http.MethodPost, Pattern: pattern, Handler: router.CreateEvictionRun, Name: "adminv1.CreateEvictionRun", Path: "/admin/v1/raft/groups/{group_name}/eviction/runs", Tracer: tracer}

	return &router
}
