# Go CRUD API

A RESTful CRUD API built with Go and MySQL. This project provides an API for creating, retrieving, updating, and deleting records.

## Prerequisites

Before running the project, ensure you have the following installed:

- [Go](https://go.dev/dl/) (latest stable version)
- [MySQL](https://dev.mysql.com/downloads/mysql/)
- Git

## 1. Clone the Repository

```bash
git clone <repository-url>
cd gocrud
```

## 2. Install Dependencies

Download the Go project dependencies:

```bash
go mod download
```

Synchronise dependencies:

```bash
go mod tidy
```



## 3. Configure Environment Variables

Create a `.env` file in the project's root directory:

```bash
touch .env
```

Add the following configuration:

```env
PORT=3000
DB_URL="root:password@tcp(localhost:3306)/gocrud?parseTime=True"
```
## 4. Run migration

Start the API locally:

```bash
cd go-crud
go run ./migrate
```

## 5. Run the Application

Start the API locally:

```bash
go run .
```




The API will be available at:

```text
http://localhost:3000
```

## Contributing

1. Fork the repository.
2. Create a feature branch.
3. Commit your changes.
4. Push your branch.
5. Open a pull request.

## License

Add your preferred project licence here.