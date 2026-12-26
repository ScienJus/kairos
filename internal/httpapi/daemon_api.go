package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/daemonobs"
	"github.com/ScienJus/kairos/internal/domain"
	"github.com/ScienJus/kairos/internal/identity"
)

func (h *Handler) daemonActor(writer http.ResponseWriter, request *http.Request, kind domain.ActorKind) (identity.Identity, bool) {
	actor, ok := h.resolveIdentity(writer, request)
	if !ok {
		return actor, false
	}
	if err := actor.Validate(); err != nil {
		writeError(writer, err)
		return actor, false
	}
	if actor.Actor.Kind != kind {
		writeError(writer, application.ErrForbidden)
		return actor, false
	}
	if h.daemonObs == nil {
		writeJSON(writer, http.StatusServiceUnavailable, errorResponse{Error: apiError{Code: "unavailable", Message: "daemon observations are unavailable"}})
		return actor, false
	}
	return actor, true
}

func (h *Handler) registerDaemonInstance(writer http.ResponseWriter, request *http.Request) {
	actor, ok := h.daemonActor(writer, request, domain.ActorAgent)
	if !ok {
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 64<<10)
	var body daemonobs.Registration
	if !decodeRequest(writer, request, &body) {
		return
	}
	value, created, err := h.daemonObs.Register(request.Context(), string(actor.Actor.ID), body)
	if err != nil {
		writeDaemonError(writer, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writer.Header().Set("Cache-Control", "no-store")
	writeJSON(writer, status, dataResponse{Data: value})
}

func (h *Handler) reportDaemonInstance(writer http.ResponseWriter, request *http.Request) {
	actor, ok := h.daemonActor(writer, request, domain.ActorAgent)
	if !ok {
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 64<<10)
	var body daemonobs.Report
	if !decodeRequest(writer, request, &body) {
		return
	}
	err := h.daemonObs.Report(request.Context(), string(actor.Actor.ID), request.PathValue("instance_id"), body)
	if err != nil {
		writeDaemonError(writer, err)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (h *Handler) getDaemonInstance(writer http.ResponseWriter, request *http.Request) {
	if _, ok := h.daemonActor(writer, request, domain.ActorHuman); !ok {
		return
	}
	value, err := h.daemonObs.Inspect(request.Context(), request.PathValue("instance_id"))
	if err != nil {
		writeDaemonError(writer, err)
		return
	}
	writer.Header().Set("Cache-Control", "no-store")
	writeJSON(writer, http.StatusOK, dataResponse{Data: value})
}

func (h *Handler) listDaemonInstances(writer http.ResponseWriter, request *http.Request) {
	if _, ok := h.daemonActor(writer, request, domain.ActorHuman); !ok {
		return
	}
	query := request.URL.Query()
	sort := query.Get("sort")
	if sort != "" && sort != "recent" && sort != "attention" {
		writeError(writer, fmt.Errorf("%w: invalid sort", application.ErrInvalidCommand))
		return
	}
	kind := fmt.Sprintf("daemon_instances:%x", sha256.Sum256([]byte(query.Get("agent_id")+"\x00"+query.Get("include_history")+"\x00"+sort)))
	page, err := parsePageRequest(request, kind, func(value daemonobs.InstanceCursor) bool {
		return !value.LastReportAt.IsZero() && value.ID != "" && value.Priority >= 0 && value.Priority <= 3
	})
	if err != nil {
		writeError(writer, err)
		return
	}
	includeHistory := false
	if raw := request.URL.Query().Get("include_history"); raw != "" {
		includeHistory, err = strconv.ParseBool(raw)
		if err != nil {
			writeError(writer, fmt.Errorf("%w: include_history must be a boolean", application.ErrInvalidCommand))
			return
		}
	}
	values, err := h.daemonObs.List(request.Context(), daemonobs.ListFilter{
		AgentID: strings.TrimSpace(request.URL.Query().Get("agent_id")), IncludeHistory: includeHistory,
		Limit: page.Limit, Before: page.After, Attention: sort == "attention",
	})
	if err != nil {
		writeDaemonError(writer, err)
		return
	}
	var next *string
	if len(values) > page.Limit {
		values = values[:page.Limit]
		cursor := daemonobs.InstanceCursor{Priority: values[len(values)-1].Priority, LastReportAt: values[len(values)-1].LastReportAt, ID: values[len(values)-1].ID}
		encoded, err := encodeCursor(kind, cursor)
		if err != nil {
			writeError(writer, err)
			return
		}
		next = &encoded
	}
	asOf := time.Now().UTC().Truncate(time.Microsecond)
	if len(values) > 0 {
		asOf = values[0].AsOf
	}
	writer.Header().Set("Cache-Control", "no-store")
	writeJSON(writer, http.StatusOK, struct {
		Data       []daemonobs.Overview `json:"data"`
		NextCursor *string              `json:"next_cursor"`
		AsOf       time.Time            `json:"as_of"`
	}{Data: values, NextCursor: next, AsOf: asOf})
}

func (h *Handler) listDaemonEvents(writer http.ResponseWriter, request *http.Request) {
	if _, ok := h.daemonActor(writer, request, domain.ActorHuman); !ok {
		return
	}
	dispatchID := request.URL.Query().Get("dispatch_id")
	if request.URL.Query().Has("dispatch_id") && strings.TrimSpace(dispatchID) == "" {
		writeError(writer, fmt.Errorf("%w: dispatch_id must not be blank", application.ErrInvalidCommand))
		return
	}
	kind := fmt.Sprintf("daemon_events:%s:%x", request.PathValue("instance_id"), sha256.Sum256([]byte(dispatchID)))
	page, err := parsePageRequest(request, kind, func(value int64) bool { return value > 0 })
	if err != nil {
		writeError(writer, err)
		return
	}
	before := int64(0)
	if page.After != nil {
		before = *page.After
	}
	values, err := h.daemonObs.DispatchEvents(request.Context(), request.PathValue("instance_id"), page.Limit, before, dispatchID)
	if err != nil {
		writeDaemonError(writer, err)
		return
	}
	var next *string
	if len(values) > page.Limit {
		values = values[:page.Limit]
		encoded, err := encodeCursor(kind, values[len(values)-1].Sequence)
		if err != nil {
			writeError(writer, err)
			return
		}
		next = &encoded
	}
	writer.Header().Set("Cache-Control", "no-store")
	writeJSON(writer, http.StatusOK, pageResponse{Data: values, NextCursor: next})
}

func writeDaemonError(writer http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "internal_error"
	switch {
	case errors.Is(err, daemonobs.ErrInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
	case errors.Is(err, daemonobs.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, daemonobs.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, daemonobs.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	}
	message := err.Error()
	if status == http.StatusInternalServerError {
		message = "internal server error"
	}
	writeJSON(writer, status, errorResponse{Error: apiError{Code: code, Message: message}})
}

func daemonScope(request *http.Request) string {
	if !request.URL.Query().Has("scope") {
		return "instance"
	}
	return request.URL.Query().Get("scope")
}

func (h *Handler) getDaemonHealth(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.daemonActor(w, r, domain.ActorHuman); !ok {
		return
	}
	window := r.URL.Query().Get("window")
	if !r.URL.Query().Has("window") {
		window = "24h"
	}
	value, err := h.daemonObs.Health(r.Context(), r.PathValue("instance_id"), daemonScope(r), window)
	if err != nil {
		writeDaemonError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, dataResponse{Data: value})
}

func (h *Handler) listDaemonRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.daemonActor(w, r, domain.ActorHuman); !ok {
		return
	}
	id, scope := r.PathValue("instance_id"), daemonScope(r)
	kind := "daemon_dispatches:" + id + ":" + scope
	page, err := parsePageRequest(r, kind, func(c daemonobs.RunCursor) bool {
		return !c.ReceivedAt.IsZero() && c.InstanceID != "" && c.Sequence > 0
	})
	if err != nil {
		writeError(w, err)
		return
	}
	values, err := h.daemonObs.Runs(r.Context(), id, scope, page.Limit, page.After)
	if err != nil {
		writeDaemonError(w, err)
		return
	}
	var next *string
	if len(values) > page.Limit {
		values = values[:page.Limit]
		encoded, err := encodeCursor(kind, values[len(values)-1].Cursor())
		if err != nil {
			writeError(w, err)
			return
		}
		next = &encoded
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, pageResponse{Data: values, NextCursor: next})
}
