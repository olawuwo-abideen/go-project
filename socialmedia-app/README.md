# Social Media API

A RESTful social media API built with Go, PostgreSQL and Redis. Users can sign up, activate their account by email, write posts, follow each other and view a personal feed.

## Features

- Signup with email activation, and login with JWT
- Create, read, update and delete posts
- Follow and unfollow users
- Personal feed with search, tags, sorting and pagination
- Roles: user, moderator and admin
- Optional Redis caching
- Rate limiting (20 requests every 5 seconds)
- Swagger documentation

## Prerequisites

- [Go](https://go.dev/dl/) (1.22 or later)
- [PostgreSQL](https://www.postgresql.org/download/)
- [golang-migrate](https://github.com/golang-migrate/migrate/tree/master/cmd/migrate)
- [Redis](https://redis.io/downloads/) (optional)
- A [Mailtrap](https://mailtrap.io/) account for sending emails
- Git

## 1. Clone the Repository

```bash
git clone <repository-url>
cd go-project/socialmedia-app
```

## 2. Install Dependencies

```bash
go mod download
```

## 3. Configure Environment Variables

Create a `.env` file in the project's root directory:

```env
# Server
ADDR=:8080
ENV=development
EXTERNAL_URL=localhost:8080
FRONTEND_URL=http://localhost:5173
CORS_ALLOWED_ORIGIN=http://localhost:5173

# Database
DB_ADDR=postgres://username:password@localhost:5432/socialmedia?sslmode=disable

# Redis (optional)
REDIS_ENABLED=false
REDIS_ADDR=localhost:6379

# Email
MAILTRAP_API_KEY=your-mailtrap-api-key
FROM_EMAIL=hello@your-domain.com

# Auth
AUTH_BASIC_USER=your-username
AUTH_BASIC_PASS=your-password
AUTH_TOKEN_SECRET=your-long-random-secret
```

## 4. Create the Database

```bash
create socialmedia
```

Then create the tables, using the same address as `DB_ADDR`:

```bash
migrate -path ./cmd/migrate/migrations -database "postgres://username:password@localhost:5432/socialmedia?sslmode=disable" up
```

## 5. Run the Application

```bash
go run ./cmd/api
```

The API runs at `http://localhost:8080/v1`. Swagger documentation is available at:

```text
http://localhost:8080/v1/swagger/index.html
```

## Endpoints

All URLs start with `/v1`.

| Method | URL                        | Description                               | Login needed |
| ------ | -------------------------- | ----------------------------------------- | ------------ |
| GET    | `/health`                  | Check the API is running                  | No           |
| POST   | `/auth/signup`             | Create an account                         | No           |
| PUT    | `/users/activate/{token}`  | Activate an account                       | No           |
| POST   | `/auth/login`              | Log in and get a token                    | No           |
| GET    | `/users/{userID}`          | Get a user                                | Yes          |
| PUT    | `/users/{userID}/follow`   | Follow a user                             | Yes          |
| PUT    | `/users/{userID}/unfollow` | Unfollow a user                           | Yes          |
| GET    | `/users/feed`              | Get your feed                             | Yes          |
| POST   | `/posts`                   | Create a post                             | Yes          |
| GET    | `/posts/{postID}`          | Get a post and its comments               | Yes          |
| PATCH  | `/posts/{postID}`          | Update a post (owner, moderator or admin) | Yes          |
| DELETE | `/posts/{postID}`          | Delete a post (owner or admin)            | Yes          |

For routes that need a login, send the token in a header:

```text
Authorization: Bearer <token>
```

### Feed Options

| Option   | Example      | Description                  |
| -------- | ------------ | ---------------------------- |
| `limit`  | `10`         | Posts per page, from 1 to 20 |
| `offset` | `20`         | Number of posts to skip      |
| `sort`   | `desc`       | `asc` or `desc`              |
| `tags`   | `go,backend` | Up to 5 tags                 |
| `search` | `golang`     | Search titles and content    |

## Run the Tests

```bash
go test ./...
```

## Test the Rate Limiter

```bash
npx autocannon -r 22 -d 1 -c 1 --renderStatusCodes http://localhost:8080/v1/health
```

## Update the Swagger Docs

Run this after changing any API comments:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.3 init -g ./api/main.go -d cmd,internal
```

## Project Structure

```text
cmd/api               HTTP handlers, routes and middleware
cmd/migrate           Database migrations and seed script
internal/auth         JWT tokens
internal/db           Database connection
internal/mailer       Email sending
internal/ratelimiter  Rate limiter
internal/store        Database queries and Redis cache
docs                  Swagger files
```

## Contributing

1. Fork the repository.
2. Create a feature branch.
3. Commit your changes.
4. Push your branch.
5. Open a pull request.

## License

Add your preferred project licence here.
