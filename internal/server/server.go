package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Server struct {
	router     *chi.Mux
	httpServer *http.Server
}

func New(port string) *Server {
	s := &Server{
		router: chi.NewRouter(),
	}

	s.router.Use(middleware.Logger)

	httpServer := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		Handler:      s.router,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	s.httpServer = httpServer

	return s
}

func (s *Server) Start(ctx context.Context) error {
	serverErrs := make(chan error, 1)

	go func() {
		log.Printf("Server is running on http://localhost%s", s.httpServer.Addr)
		if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrs <- fmt.Errorf("Server run error: %w", err)
		}
	}()

	select {
	case err := <-serverErrs:
		return err
	case <-ctx.Done():
		log.Println("Shutting down gracefully...")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("Could not stop gracefully: %w", err)
	}

	log.Println("Server stopped.")
	return nil
}
