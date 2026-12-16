package server

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/slupx/hux/web"
)

// AuthHandler handles admin authentication and route protection middleware (DIP).
type AuthHandler interface {
	Login(w http.ResponseWriter, r *http.Request)
	Logout(w http.ResponseWriter, r *http.Request)
	Me(w http.ResponseWriter, r *http.Request)
	RequireAuth(next http.Handler) http.Handler
}

// RoutingHandler handles CRUD endpoints for targets, pipes, and connections (DIP).
type RoutingHandler interface {
	CreateTarget(w http.ResponseWriter, r *http.Request)
	ListTargets(w http.ResponseWriter, r *http.Request)
	GetTarget(w http.ResponseWriter, r *http.Request)
	UpdateTarget(w http.ResponseWriter, r *http.Request)
	DeleteTarget(w http.ResponseWriter, r *http.Request)

	CreatePipe(w http.ResponseWriter, r *http.Request)
	ListPipes(w http.ResponseWriter, r *http.Request)
	GetPipe(w http.ResponseWriter, r *http.Request)
	UpdatePipe(w http.ResponseWriter, r *http.Request)
	DeletePipe(w http.ResponseWriter, r *http.Request)
	ListPipeConnections(w http.ResponseWriter, r *http.Request)

	CreateConnection(w http.ResponseWriter, r *http.Request)
	ListConnections(w http.ResponseWriter, r *http.Request)
	GetConnection(w http.ResponseWriter, r *http.Request)
	UpdateConnection(w http.ResponseWriter, r *http.Request)
	DeleteConnection(w http.ResponseWriter, r *http.Request)
}

// IngestHandler handles incoming webhook ingestion and stored event retrieval (DIP).
type IngestHandler interface {
	HandleIngest(w http.ResponseWriter, r *http.Request)
	HandleGetEvent(w http.ResponseWriter, r *http.Request)
}

// StreamHandler handles live WebSocket event streaming for CLI listeners (DIP).
type StreamHandler interface {
	HandleListen(w http.ResponseWriter, r *http.Request)
}

// DeliveryHandler handles listing, inspecting, and retrying deliveries (DIP).
type DeliveryHandler interface {
	ListDeliveries(w http.ResponseWriter, r *http.Request)
	GetDelivery(w http.ResponseWriter, r *http.Request)
	RetryDelivery(w http.ResponseWriter, r *http.Request)
	RetryAllDLQ(w http.ResponseWriter, r *http.Request)
}

func (s *Server) MountRoutes(
	authHandler AuthHandler,
	routingHandler RoutingHandler,
	ingestHandler IngestHandler,
	deliveryHandler DeliveryHandler,
	streamHandler StreamHandler,
	metricsHandler http.Handler,
) {
	s.router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hux server is here)"))
	})

	if metricsHandler != nil {
		// TODO(security): Restrict /metrics to internal/scraper network or require auth in production.
		s.router.Handle("/metrics", metricsHandler)
	}

	if ingestHandler != nil {
		// TODO(security): Add per-slug rate limiting middleware to this group.
		s.router.Group(func(r chi.Router) {
			r.Post("/in/{slug}", ingestHandler.HandleIngest)
			r.Get("/in/{slug}", ingestHandler.HandleIngest)
			r.Put("/in/{slug}", ingestHandler.HandleIngest)
			r.Patch("/in/{slug}", ingestHandler.HandleIngest)
		})
	}

	s.router.Route("/api/v1", func(r chi.Router) {
		if authHandler != nil {
			r.Post("/auth/login", authHandler.Login)
			r.Get("/auth/me", authHandler.Me)
		}

		// Protected management API routes.
		// TODO(security): Add general API rate limiting middleware in addition to login rate limiting.
		r.Group(func(r chi.Router) {
			if authHandler != nil {
				r.Use(authHandler.RequireAuth)
				r.Post("/auth/logout", authHandler.Logout)
			}

			if routingHandler != nil {
				r.Route("/targets", func(r chi.Router) {
					r.Post("/", routingHandler.CreateTarget)
					r.Get("/", routingHandler.ListTargets)
					r.Get("/{id}", routingHandler.GetTarget)
					r.Put("/{id}", routingHandler.UpdateTarget)
					r.Delete("/{id}", routingHandler.DeleteTarget)
				})

				r.Route("/pipes", func(r chi.Router) {
					r.Post("/", routingHandler.CreatePipe)
					r.Get("/", routingHandler.ListPipes)
					r.Get("/{id}", routingHandler.GetPipe)
					r.Put("/{id}", routingHandler.UpdatePipe)
					r.Delete("/{id}", routingHandler.DeletePipe)
					r.Get("/{id}/connections", routingHandler.ListPipeConnections)
					if streamHandler != nil {
						r.Get("/{id}/stream", streamHandler.HandleListen)
					}
				})

				r.Route("/connections", func(r chi.Router) {
					r.Post("/", routingHandler.CreateConnection)
					r.Get("/", routingHandler.ListConnections)
					r.Get("/{id}", routingHandler.GetConnection)
					r.Put("/{id}", routingHandler.UpdateConnection)
					r.Delete("/{id}", routingHandler.DeleteConnection)
				})
			}

			if ingestHandler != nil {
				r.Get("/events/{id}", ingestHandler.HandleGetEvent)
			}

			if deliveryHandler != nil {
				r.Route("/deliveries", func(r chi.Router) {
					r.Get("/", deliveryHandler.ListDeliveries)
					r.Post("/retry-dlq", deliveryHandler.RetryAllDLQ)
					r.Get("/{id}", deliveryHandler.GetDelivery)
					r.Post("/{id}/retry", deliveryHandler.RetryDelivery)
				})
			}
		})
	})

	dist, err := web.DistFS()
	if err != nil {
		slog.Error("failed to load embedded web UI", "err", err)
		return
	}
	s.router.Handle("/*", spaHandler(dist))
}
