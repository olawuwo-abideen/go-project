# Go Booking API

A RESTful cinema seat booking API built with Go and Redis. A user holds a seat for 2 minutes, then confirms or releases it. Seats that aren't confirmed in time become free again.

## Prerequisites

Before running the project, ensure you have the following installed:

- [Go](https://go.dev/dl/) (1.25.3 or later)
- [Redis](https://redis.io/downloads/), or [Docker](https://www.docker.com/products/docker-desktop/) to run Redis in a container
- Git

## 1. Clone the Repository

```bash
git clone <repository-url>
cd go-project/go-booking
```

## 2. Install Dependencies

```bash
go mod download
```

## 3. Start Redis

The API expects Redis at `localhost:6379`. Use one of these options, not both.

With Docker:

```bash
docker compose up -d redis
```

With Homebrew on a Mac:

```bash
brew services start redis
```

## 4. Run the Application

```bash
go run .
```

The API runs at `http://localhost:8080`. Swagger documentation is available at:

```text
http://localhost:8080/swagger/index.html
```

## Endpoints

| Method | URL                                     | Description               |
| ------ | --------------------------------------- | ------------------------- |
| GET    | `/movies`                               | List movies               |
| GET    | `/movies/{movieID}/seats`               | List taken seats          |
| POST   | `/movies/{movieID}/seats/{seatID}/hold` | Hold a seat for 2 minutes |
| PUT    | `/sessions/{sessionID}/confirm`         | Confirm a booking         |
| DELETE | `/sessions/{sessionID}`                 | Release a seat            |

The POST, PUT and DELETE endpoints need a JSON body:

```json
{ "user_id": "john" }
```

## Example

```bash
curl -X POST http://localhost:8080/movies/inception/seats/A1/hold \
  -H "Content-Type: application/json" \
  -d '{"user_id":"john"}'
```

## Run the Tests

Redis must be running first:

```bash
go test ./...
```

## Update the Swagger Docs

Run this after changing any API comments:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init
```

## Contributing

1. Fork the repository.
2. Create a feature branch.
3. Commit your changes.
4. Push your branch.
5. Open a pull request.

## License

Add your preferred project licence here.
