package main

import (
	"log"
	"net/http"

	httpSwagger "github.com/swaggo/http-swagger/v2"

	_ "github.com/olawuwo-abideen/go-project/go-booking/docs"
	"github.com/olawuwo-abideen/go-project/go-booking/internal/adapters/redis"
	"github.com/olawuwo-abideen/go-project/go-booking/internal/booking"
	"github.com/olawuwo-abideen/go-project/go-booking/internal/utils"
)

// @title Go Booking API
// @version 1.0
// @description Cinema seat booking with Go and Redis
// @host localhost:8080
// @BasePath /
func main() {
	mux := http.NewServeMux()

	store := booking.NewRedisStore(redis.NewClient("localhost:6379"))
	svc := booking.NewService(store)
	bookingHandler := booking.NewHandler(svc)

	// Movies and seats
	mux.HandleFunc("GET /movies", listMovies)
	mux.HandleFunc("GET /movies/{movieID}/seats", bookingHandler.ListSeats)
	mux.HandleFunc("POST /movies/{movieID}/seats/{seatID}/hold", bookingHandler.HoldSeat)

	// Sessions
	mux.HandleFunc("PUT /sessions/{sessionID}/confirm", bookingHandler.ConfirmSession)
	mux.HandleFunc("DELETE /sessions/{sessionID}", bookingHandler.ReleaseSession)

	// Swagger
	mux.Handle("GET /swagger/", httpSwagger.WrapHandler)

	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}

// @Summary List movies
// @Tags movies
// @Produce json
// @Success 200 {array} booking.Movie
// @Router /movies [get]
func listMovies(w http.ResponseWriter, r *http.Request) {
	utils.WriteJSON(w, http.StatusOK, booking.Movies)
}
