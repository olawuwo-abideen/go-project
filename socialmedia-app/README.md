# Social Media API

A social media backend written in Go. It has accounts with two-factor login, posts with images, comments, likes, three kinds of feed, private accounts, live chat, live notifications and a separate admin area.

![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-4169E1?logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-optional-DC382D?logo=redis&logoColor=white)

## Contents

- [Features](#features)
- [System design](#system-design)
- [Database design](#database-design)
- [Getting started](#getting-started)
- [Settings](#settings)
- [API endpoints](#api-endpoints)
- [Live chat and notifications](#live-chat-and-notifications)
- [Security](#security)
- [Project structure](#project-structure)
- [Tests](#tests)
- [Known limits](#known-limits)

## Features

- **Accounts:** sign up, email verification, password reset, logout, two-factor login, and account deletion confirmed by an emailed code
- **Profiles:** profile images, private accounts, follow requests, blocking and reporting
- **Posts:** up to 4 images each, tags, likes, comments and replies
- **Feeds:** following, latest, trending and personalised
- **Chat:** live private messages, typing, read receipts, and image or PDF attachments
- **Notifications:** live alerts for likes, comments, replies and follows, with settings for each
- **Admin:** reports, suspensions, bans, content removal, statistics, audit logs and feature flags

**Built with:** Go, [chi](https://github.com/go-chi/chi), PostgreSQL, Redis, [coder/websocket](https://github.com/coder/websocket), Amazon S3, Mailtrap, JWT, Zap and Swagger.

## System design

![System design of the Social Media API](assets/system-design.png)

1. **Normal requests** pass through middleware, which checks the rate limit and the login. A handler then does the work and saves through the Store to PostgreSQL.
2. **Live chat** uses a WebSocket, opened with a one-time ticket. Messages are saved first, then sent to whoever is online.
3. **Files** are uploaded to a private S3 bucket. The app gets a temporary link and downloads straight from S3.
4. **Redis** is optional and speeds up user lookups.

## Database design

24 tables in PostgreSQL. The names below are easier to read than the real ones: `PostLike` is `post_likes` in the database. `PK` is the primary key, `FK` is a link to another table, and `UK` means the value must be unique.

![Database Design Image of Social Media API](assets/socialmedia-db-design.png)

### Users and login

```mermaid
erDiagram
  User ||--o| AccountDeletionCode : "deletes with"
  User ||--o{ PasswordReset : "resets with"
  User ||--o{ Session : "logs in with"
  Role ||--o{ User : "has"
  User ||--o{ UserInvitation : "verifies with"
  Role {
    int id PK
    string name UK
    int level
    string description
  }
  User {
    int id PK
    string email UK
    string username UK
    string password
    datetime created_at
    bool is_active
    int role_id FK
    uuid uuid UK
    string first_name
    string last_name
    string bio
    date dob
    string profile_image
    bool two_factor_enabled
    bool is_private
    datetime suspended_until
    datetime banned_at
  }
  UserInvitation {
    string token PK
    int user_id FK
    datetime expiry
  }
  Session {
    uuid id PK
    int user_id FK
    datetime expiry
  }
  PasswordReset {
    string token PK
    int user_id FK
    datetime expiry
  }
  AccountDeletionCode {
    int user_id PK, FK
    string code_hash
    int attempts
    datetime created_at
    datetime expiry
  }
```

`User` also has a few columns for 2FA and moderation that are only in the full version below.

### Following and blocking

```mermaid
erDiagram
  User ||--o{ FollowRequest : "asks"
  User ||--o{ FollowRequest : "is asked"
  User ||--o{ Follower : "is followed"
  User ||--o{ Follower : "follows"
  User ||--o{ UserBlock : "is blocked"
  User ||--o{ UserBlock : "blocks"
  Follower {
    int user_id PK, FK
    int follower_id PK, FK
    datetime created_at
  }
  FollowRequest {
    int requester_id PK, FK
    int target_id PK, FK
    datetime created_at
  }
  UserBlock {
    int blocker_id PK, FK
    int blocked_id PK, FK
    datetime created_at
  }
  User {
    int id PK
    string username UK
  }
```

`Follower.user_id` is the person who follows, and `follower_id` is the person being followed.

### Posts, comments and reports

```mermaid
erDiagram
  Comment ||--o{ CommentLike : "gets"
  User ||--o{ CommentLike : "gives"
  Comment ||--o{ CommentReport : "is reported"
  User ||--o{ CommentReport : "reports"
  Comment |o--o{ Comment : "has replies"
  Post ||--o{ Comment : "has"
  User ||--o{ Comment : "writes"
  Post ||--o{ PostImage : "has"
  Post ||--o{ PostLike : "gets"
  User ||--o{ PostLike : "gives"
  User ||--o{ Post : "writes"
  User ||--o{ UserReport : "is reported"
  User ||--o{ UserReport : "reports"
  Post {
    int id PK
    string title
    int user_id FK
    string content
    datetime created_at
    string_list tags
    datetime updated_at
    int version
    datetime removed_at
    string removed_reason
  }
  PostImage {
    int id PK
    int post_id FK
    string image_key
    datetime created_at
  }
  PostLike {
    int post_id PK, FK
    int user_id PK, FK
    datetime created_at
  }
  Comment {
    int id PK
    int post_id FK
    int user_id FK
    string content
    datetime created_at
    int parent_id FK
    datetime removed_at
    string removed_reason
  }
  CommentLike {
    int comment_id PK, FK
    int user_id PK, FK
    datetime created_at
  }
  CommentReport {
    int id PK
    int comment_id FK
    int user_id FK
    string reason
    string details
    datetime created_at
    string status
    string admin_note
  }
  UserReport {
    int id PK
    int reporter_id FK
    int reported_user_id FK
    string reason
    string details
    string status
    datetime created_at
    string admin_note
  }
  User {
    int id PK
    string username UK
  }
```

### Chat and notifications

```mermaid
erDiagram
  Conversation ||--o{ ConversationMember : "has"
  User ||--o{ ConversationMember : "joins"
  User |o--o{ Conversation : "starts"
  Conversation ||--o{ Message : "contains"
  User ||--o{ Message : "sends"
  User ||--o| NotificationPreference : "sets"
  User ||--o{ Notification : "causes"
  Comment |o--o{ Notification : "about"
  Post |o--o{ Notification : "about"
  User ||--o{ Notification : "receives"
  Conversation {
    int id PK
    string direct_key UK
    int created_by FK
    datetime created_at
  }
  ConversationMember {
    int conversation_id PK, FK
    int user_id PK, FK
    int last_read_message_id
    datetime joined_at
  }
  Message {
    int id PK
    int conversation_id FK
    int sender_id FK
    string content
    string client_id
    datetime created_at
    json attachment
  }
  Notification {
    int id PK
    int user_id FK
    int actor_id FK
    string type
    int post_id FK
    int comment_id FK
    datetime read_at
    datetime deleted_at
    datetime created_at
  }
  NotificationPreference {
    int user_id PK, FK
    bool likes
    bool comments
    bool follows
  }
  User {
    int id PK
    string username UK
  }
```

### Admin

```mermaid
erDiagram
  AdminSession {
    uuid id PK
    string email
    datetime expiry
  }
  AdminAuditLog {
    int id PK
    string admin_email
    string action
    string target_type
    string target_id
    json details
    string ip
    datetime created_at
  }
  FeatureFlag {
    int id PK
    string key UK
    string description
    bool enabled
    datetime updated_at
  }
```

The admin's email and password are settings, not a table. These tables hold admin logins, everything admins have done, and the features they can switch on or off.

<details>
<summary><b>Full design in DBML</b> (paste it into <a href="https://dbdiagram.io/d/6b36e4dbace9c33948547ebe">dbdiagram.io</a>)</summary>

```dbml
// Users and login

Table Role {
  id int [pk, increment]
  name string [unique, note: 'user, moderator or admin']
  level int [default: 0]
  description string [null]
}

Table User {
  id int [pk, increment]
  email string [unique]
  username string [unique]
  password string [note: 'hashed']
  created_at datetime
  is_active bool [default: false]
  role_id int
  uuid uuid [unique]
  first_name string
  last_name string
  bio string
  dob date [null]
  updated_at datetime
  profile_image string [note: 'file name in S3']
  two_factor_secret string [null]
  two_factor_enabled bool [default: false]
  two_factor_last_step int [default: 0]
  two_factor_failures int [default: 0]
  two_factor_locked_until datetime [null]
  is_private bool [default: false]
  suspended_until datetime [null]
  banned_at datetime [null]
  moderation_reason string
}

Table UserInvitation {
  token string [pk, note: 'email verification token, hashed']
  user_id int
  expiry datetime
}

Table Session {
  id uuid [pk]
  user_id int
  expiry datetime
}

Table PasswordReset {
  token string [pk, note: 'hashed']
  user_id int
  expiry datetime
}

Table AccountDeletionCode {
  user_id int [pk]
  code_hash string [note: '6-digit code, hashed']
  attempts int [default: 0]
  created_at datetime
  expiry datetime
}

// Following and blocking

Table Follower {
  user_id int [note: 'the person who follows']
  follower_id int [note: 'the person being followed']
  created_at datetime

  indexes {
    (user_id, follower_id) [pk]
  }
}

Table FollowRequest {
  requester_id int
  target_id int
  created_at datetime

  indexes {
    (requester_id, target_id) [pk]
  }
}

Table UserBlock {
  blocker_id int
  blocked_id int
  created_at datetime

  indexes {
    (blocker_id, blocked_id) [pk]
  }
}

// Posts and comments

Table Post {
  id int [pk, increment]
  title string
  user_id int
  content string
  created_at datetime
  tags string[] [null]
  updated_at datetime
  version int [null, default: 0]
  removed_at datetime [null]
  removed_reason string
}

Table PostImage {
  id int [pk, increment]
  post_id int
  image_key string [note: 'file name in S3']
  created_at datetime
}

Table PostLike {
  post_id int
  user_id int
  created_at datetime

  indexes {
    (post_id, user_id) [pk]
  }
}

Table Comment {
  id int [pk, increment]
  post_id int
  user_id int
  content string
  created_at datetime
  parent_id int [null, note: 'set when it is a reply']
  removed_at datetime [null]
  removed_reason string
}

Table CommentLike {
  comment_id int
  user_id int
  created_at datetime

  indexes {
    (comment_id, user_id) [pk]
  }
}

// Chat

Table Conversation {
  id int [pk, increment]
  direct_key string [unique, null, note: 'such as 1:2, so two people only have one chat']
  created_by int [null]
  created_at datetime
}

Table ConversationMember {
  conversation_id int
  user_id int
  last_read_message_id int [default: 0]
  joined_at datetime

  indexes {
    (conversation_id, user_id) [pk]
  }
}

Table Message {
  id int [pk, increment]
  conversation_id int
  sender_id int
  content string
  client_id string [null, note: 'stops a message being saved twice']
  created_at datetime
  attachment json [null, note: 'key, name, type and size of the file']

  indexes {
    (conversation_id, sender_id, client_id) [unique]
  }
}

// Notifications

Table Notification {
  id int [pk, increment]
  user_id int [note: 'who gets it']
  actor_id int [note: 'who did it']
  type string [note: 'post_like, comment_like, comment, reply, follow, follow_request or follow_accepted']
  post_id int [null]
  comment_id int [null]
  read_at datetime [null]
  deleted_at datetime [null]
  created_at datetime
}

Table NotificationPreference {
  user_id int [pk]
  likes bool [default: true]
  comments bool [default: true]
  follows bool [default: true]
}

// Reports

Table UserReport {
  id int [pk, increment]
  reporter_id int
  reported_user_id int
  reason string
  details string
  status string [default: 'pending', note: 'pending, reviewing, resolved or dismissed']
  created_at datetime
  admin_note string

  indexes {
    (reporter_id, reported_user_id) [unique]
  }
}

Table CommentReport {
  id int [pk, increment]
  comment_id int
  user_id int
  reason string
  details string
  created_at datetime
  status string [default: 'pending', note: 'pending, reviewing, resolved or dismissed']
  admin_note string

  indexes {
    (comment_id, user_id) [unique]
  }
}

// Admin

Table AdminSession {
  id uuid [pk]
  email string
  expiry datetime
}

Table AdminAuditLog {
  id int [pk, increment]
  admin_email string
  action string
  target_type string
  target_id string
  details json
  ip string
  created_at datetime
}

Table FeatureFlag {
  id int [pk, increment]
  key string [unique]
  description string
  enabled bool [default: true]
  updated_at datetime
}

// Links between tables

Ref: User.role_id > Role.id
Ref: UserInvitation.user_id > User.id // the code uses this link, but the database does not enforce it
Ref: Session.user_id > User.id
Ref: PasswordReset.user_id > User.id
Ref: AccountDeletionCode.user_id - User.id

Ref: Follower.follower_id > User.id
Ref: Follower.user_id > User.id
Ref: FollowRequest.requester_id > User.id
Ref: FollowRequest.target_id > User.id
Ref: UserBlock.blocked_id > User.id
Ref: UserBlock.blocker_id > User.id

Ref: Post.user_id > User.id
Ref: PostImage.post_id > Post.id
Ref: PostLike.post_id > Post.id
Ref: PostLike.user_id > User.id
Ref: Comment.parent_id > Comment.id
Ref: Comment.post_id > Post.id
Ref: Comment.user_id > User.id
Ref: CommentLike.comment_id > Comment.id
Ref: CommentLike.user_id > User.id

Ref: Conversation.created_by > User.id
Ref: ConversationMember.conversation_id > Conversation.id
Ref: ConversationMember.user_id > User.id
Ref: Message.conversation_id > Conversation.id
Ref: Message.sender_id > User.id

Ref: Notification.actor_id > User.id
Ref: Notification.comment_id > Comment.id
Ref: Notification.post_id > Post.id
Ref: Notification.user_id > User.id
Ref: NotificationPreference.user_id - User.id

Ref: UserReport.reported_user_id > User.id
Ref: UserReport.reporter_id > User.id
Ref: CommentReport.comment_id > Comment.id
Ref: CommentReport.user_id > User.id
```

</details>

## Getting started

### You need

- Go 1.22 or newer
- PostgreSQL
- [golang-migrate](https://github.com/golang-migrate/migrate): `brew install golang-migrate`
- [swag](https://github.com/swaggo/swag), to rebuild the API docs: `go install github.com/swaggo/swag/cmd/swag@v1.16.3`

### 1. Get the code

```bash
git clone https://github.com/olawuwo-abideen/go-project.git
cd go-project/socialmedia-app
```

### 2. Create the database

```bash
createdb socialmedia
```

Or use Docker, which starts PostgreSQL and Redis:

```bash
docker compose up -d
```

The Docker database address is `postgres://admin:adminpassword@localhost:5432/socialnetwork?sslmode=disable`.

### 3. Add your settings

Create a file called `.env`:

```env
DB_ADDR=postgres://postgres:password@localhost:5432/socialmedia?sslmode=disable
AUTH_TOKEN_SECRET=change-me-to-a-long-random-text
ADMIN_EMAIL=admin@example.com
ADMIN_PASSWORD='change-me-too'
```

`openssl rand -hex 32` makes a good `AUTH_TOKEN_SECRET`. Never commit `.env`.

### 4. Create the tables and start

```bash
migrate -path=./cmd/migrate/migrations -database="YOUR_DB_ADDR" up
go run ./cmd/api
```

The API is at `http://localhost:8080/v1` and the Swagger docs are at [localhost:8080/v1/swagger/index.html](http://localhost:8080/v1/swagger/index.html).

### 5. Make your first account

```bash
curl -X POST http://localhost:8080/v1/auth/signup \
  -d '{"firstname":"John","lastname":"Doe","username":"john","email":"john@example.com","password":"password123","dob":"2000-01-31"}'
```

In development, emails are printed in the terminal. Copy the token from the end of the link:

```bash
curl -X POST http://localhost:8080/v1/auth/verify-email -d '{"token":"TOKEN_FROM_TERMINAL"}'

curl -X POST http://localhost:8080/v1/auth/login -d '{"email":"john@example.com","password":"password123"}'
```

Send the login token with every other request, as `Authorization: Bearer <token>`.

### After changing the API comments

```bash
swag init -g ./api/main.go -d cmd,internal
```

## Settings

| Name                                                       | Default                      | What it does                                                                                          |
| ---------------------------------------------------------- | ---------------------------- | ----------------------------------------------------------------------------------------------------- |
| `ADDR`                                                     | `:8080`                      | Address the server listens on                                                                         |
| `ENV`                                                      | `development`                | Set to `production` to send real emails                                                               |
| `EXTERNAL_URL`                                             | `localhost:8080`             | Public address of the API                                                                             |
| `FRONTEND_URL`                                             | `http://localhost:5173`      | Used in the links inside emails                                                                       |
| `CORS_ALLOWED_ORIGIN`                                      | `http://localhost:5174`      | Website allowed to call the API                                                                       |
| `DB_ADDR`                                                  | local PostgreSQL             | Database address                                                                                      |
| `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`                   | `30`                         | Database connection limits                                                                            |
| `DB_MAX_IDLE_TIME`                                         | `15m`                        | When unused connections are closed                                                                    |
| `AUTH_TOKEN_SECRET`                                        | `example`                    | Signs login tokens. **Always change it**                                                              |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD`                            | empty                        | Admin login. The password needs at least 10 characters, and the admin area is off when both are empty |
| `AUTH_BASIC_USER`, `AUTH_BASIC_PASS`                       | `admin`                      | Login for `/v1/debug/vars`. **Always change them**                                                    |
| `REDIS_ENABLED`                                            | `false`                      | Turns the cache on                                                                                    |
| `REDIS_ADDR`, `REDIS_PW`, `REDIS_DB`                       | `localhost:6379`, empty, `0` | Redis connection                                                                                      |
| `RATE_LIMITER_ENABLED`                                     | `true`                       | Turns the rate limiter on                                                                             |
| `RATELIMITER_REQUESTS_COUNT`                               | `20`                         | Requests allowed every 5 seconds from one address                                                     |
| `TRUST_PROXY`                                              | `false`                      | Set to `true` only behind a proxy such as Nginx                                                       |
| `S3_BUCKET`                                                | empty                        | Bucket for files. Uploads are off when empty                                                          |
| `AWS_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | empty                        | AWS login for S3                                                                                      |
| `MAILTRAP_API_KEY`, `FROM_EMAIL`                           | empty                        | Needed when `ENV=production`                                                                          |

## API endpoints

97 endpoints, all under `/v1`. Swagger has the full details, and you can try them there.

<details>
<summary><b>Auth</b> (8)</summary>

| Method | Endpoint                          | What it does                  |
| ------ | --------------------------------- | ----------------------------- |
| POST   | `/auth/forget-password`           | Ask for a password reset      |
| POST   | `/auth/login`                     | Log in                        |
| POST   | `/auth/logout`                    | Log out                       |
| POST   | `/auth/resend-verification-email` | Resend the verification email |
| POST   | `/auth/reset-password`            | Reset a password              |
| POST   | `/auth/signup`                    | Sign up                       |
| POST   | `/auth/verify-email`              | Verify an email address       |
| POST   | `/auth/verify-otp`                | Finish logging in with 2FA    |

</details>

<details>
<summary><b>Profile</b> (15)</summary>

| Method | Endpoint                                     | What it does                      |
| ------ | -------------------------------------------- | --------------------------------- |
| GET    | `/users/me`                                  | Get my profile                    |
| PATCH  | `/users/me`                                  | Update my profile                 |
| GET    | `/users/me/blocked`                          | List the users I have blocked     |
| POST   | `/users/me/confirm-2fa`                      | Confirm 2FA                       |
| POST   | `/users/me/delete-account`                   | Ask to delete my account          |
| POST   | `/users/me/delete-account/confirm`           | Delete my account                 |
| POST   | `/users/me/disable-2fa`                      | Turn off 2FA                      |
| POST   | `/users/me/enable-2fa`                       | Turn on 2FA                       |
| GET    | `/users/me/follow-requests`                  | List my follow requests           |
| PUT    | `/users/me/follow-requests/{userID}/accept`  | Accept a follow request           |
| PUT    | `/users/me/follow-requests/{userID}/decline` | Decline a follow request          |
| PUT    | `/users/me/profile-image`                    | Update my profile image           |
| GET    | `/users/me/reports`                          | List the reports I submitted      |
| GET    | `/users/me/reports/{reportID}`               | Get one report I submitted        |
| PATCH  | `/users/me/visibility`                       | Make my account private or public |

</details>

<details>
<summary><b>Users</b> (9)</summary>

| Method | Endpoint                    | What it does                            |
| ------ | --------------------------- | --------------------------------------- |
| PUT    | `/users/activate/{token}`   | Activate an account from the email link |
| GET    | `/users/{userID}`           | Get a user's profile                    |
| PUT    | `/users/{userID}/block`     | Block a user                            |
| PUT    | `/users/{userID}/follow`    | Follow a user                           |
| GET    | `/users/{userID}/followers` | List a user's followers                 |
| GET    | `/users/{userID}/following` | List who a user follows                 |
| POST   | `/users/{userID}/report`    | Report a user                           |
| PUT    | `/users/{userID}/unblock`   | Unblock a user                          |
| PUT    | `/users/{userID}/unfollow`  | Unfollow a user                         |

</details>

<details>
<summary><b>Posts</b> (13)</summary>

| Method | Endpoint                           | What it does                 |
| ------ | ---------------------------------- | ---------------------------- |
| POST   | `/posts`                           | Create a post                |
| GET    | `/posts/{postID}`                  | Get a post                   |
| PATCH  | `/posts/{postID}`                  | Update my post               |
| DELETE | `/posts/{postID}`                  | Delete my post               |
| POST   | `/posts/{postID}/images`           | Add an image to my post      |
| DELETE | `/posts/{postID}/images/{imageID}` | Remove an image from my post |
| PUT    | `/posts/{postID}/like`             | Like a post                  |
| GET    | `/posts/{postID}/likes`            | List who liked a post        |
| GET    | `/posts/{postID}/likes/count`      | Get a post's like count      |
| PUT    | `/posts/{postID}/unlike`           | Unlike a post                |
| GET    | `/users/me/posts`                  | Get all my posts             |
| GET    | `/users/me/posts/{postID}`         | Get one of my posts          |
| GET    | `/users/{userID}/posts`            | Get all posts by a user      |

</details>

<details>
<summary><b>Comments</b> (9)</summary>

| Method | Endpoint                                       | What it does                  |
| ------ | ---------------------------------------------- | ----------------------------- |
| GET    | `/posts/{postID}/comments`                     | List the comments on a post   |
| POST   | `/posts/{postID}/comments`                     | Comment on a post             |
| GET    | `/posts/{postID}/comments/{commentID}`         | Get one comment               |
| DELETE | `/posts/{postID}/comments/{commentID}`         | Delete my comment             |
| PUT    | `/posts/{postID}/comments/{commentID}/like`    | Like a comment                |
| GET    | `/posts/{postID}/comments/{commentID}/replies` | List the replies to a comment |
| POST   | `/posts/{postID}/comments/{commentID}/replies` | Reply to a comment            |
| POST   | `/posts/{postID}/comments/{commentID}/report`  | Report a comment              |
| PUT    | `/posts/{postID}/comments/{commentID}/unlike`  | Unlike a comment              |

</details>

<details>
<summary><b>Feed</b> (4)</summary>

| Method | Endpoint             | What it does                           |
| ------ | -------------------- | -------------------------------------- |
| GET    | `/feed/latest`       | Latest feed                            |
| GET    | `/feed/personalised` | Personalised feed                      |
| GET    | `/feed/trending`     | Trending feed                          |
| GET    | `/users/feed`        | Posts from people I follow, and my own |

</details>

<details>
<summary><b>Chat</b> (9)</summary>

| Method | Endpoint                                      | What it does                  |
| ------ | --------------------------------------------- | ----------------------------- |
| GET    | `/conversations`                              | List my chats                 |
| POST   | `/conversations`                              | Start a private chat          |
| GET    | `/conversations/{conversationID}`             | Get one chat                  |
| POST   | `/conversations/{conversationID}/attachments` | Send a file in a chat         |
| GET    | `/conversations/{conversationID}/messages`    | Get messages                  |
| POST   | `/conversations/{conversationID}/messages`    | Send a message                |
| POST   | `/conversations/{conversationID}/read`        | Mark messages as read         |
| GET    | `/ws`                                         | Open the live chat connection |
| POST   | `/ws/ticket`                                  | Get a WebSocket ticket        |

</details>

<details>
<summary><b>Notifications</b> (9)</summary>

| Method | Endpoint                               | What it does                    |
| ------ | -------------------------------------- | ------------------------------- |
| GET    | `/notifications`                       | Get my notifications            |
| DELETE | `/notifications`                       | Clear my notifications          |
| GET    | `/notifications/preferences`           | Get my notification settings    |
| PATCH  | `/notifications/preferences`           | Update my notification settings |
| POST   | `/notifications/read-all`              | Mark all notifications as read  |
| GET    | `/notifications/unread-count`          | Get my unread count             |
| GET    | `/notifications/{notificationID}`      | Get one notification            |
| DELETE | `/notifications/{notificationID}`      | Delete a notification           |
| PATCH  | `/notifications/{notificationID}/read` | Mark a notification as read     |

</details>

<details>
<summary><b>Admin</b> (20)</summary>

| Method | Endpoint                             | What it does          |
| ------ | ------------------------------------ | --------------------- |
| GET    | `/admin/audit-logs`                  | Get audit logs        |
| GET    | `/admin/comments`                    | List comments         |
| POST   | `/admin/comments/{commentID}/remove` | Remove a comment      |
| GET    | `/admin/dashboard/stats`             | Platform statistics   |
| GET    | `/admin/feature-flags`               | Get feature flags     |
| PATCH  | `/admin/feature-flags/{flagID}`      | Update a feature flag |
| GET    | `/admin/health`                      | Platform health       |
| POST   | `/admin/login`                       | Admin login           |
| POST   | `/admin/logout`                      | Admin logout          |
| GET    | `/admin/metrics`                     | Platform metrics      |
| GET    | `/admin/posts`                       | List posts            |
| POST   | `/admin/posts/{postID}/remove`       | Remove a post         |
| GET    | `/admin/reports`                     | Get reported content  |
| GET    | `/admin/reports/{reportID}`          | Get report details    |
| PATCH  | `/admin/reports/{reportID}`          | Update a report       |
| GET    | `/admin/users`                       | List users            |
| GET    | `/admin/users/{userID}`              | Get user details      |
| PATCH  | `/admin/users/{userID}`              | Update a user         |
| POST   | `/admin/users/{userID}/ban`          | Ban a user            |
| POST   | `/admin/users/{userID}/suspend`      | Suspend a user        |

</details>

<details>
<summary><b>Health</b> (1)</summary>

| Method | Endpoint  | What it does                |
| ------ | --------- | --------------------------- |
| GET    | `/health` | Check the server is running |

</details>

Successful responses look like `{"data": ...}` and errors look like `{"error": "..."}`.

## Live chat and notifications

1. Call `POST /v1/ws/ticket` with your login token. The ticket works once, for 30 seconds.
2. Connect to `ws://localhost:8080/v1/ws?ticket=YOUR_TICKET`. Swagger can't open WebSockets, so use Postman or your app.
3. Send and receive events as JSON.

| Event              | Direction     | Meaning                                |
| ------------------ | ------------- | -------------------------------------- |
| `connected`        | server to app | You are online                         |
| `message.send`     | app to server | Send a message                         |
| `message.new`      | server to app | A message arrived, or yours was saved  |
| `message.read`     | both          | Everything up to `message_id` was read |
| `typing`           | both          | Someone is typing                      |
| `notification.new` | server to app | A like, comment, reply or follow       |
| `error`            | server to app | Your last event didn't work            |

```json
{
  "type": "message.send",
  "conversation_id": 1,
  "content": "Hi Mary",
  "client_id": "a1"
}
```

`client_id` is made by your app. If the connection drops and you send the same message again, it is only saved once.

## Security

- Logging out, resetting a password, a suspension or a ban ends the login on the server, not only in the app.
- Reset and verification tokens are stored hashed.
- Only the owner can change or delete a post or comment. Admins can remove them through the admin area.
- Admin logins are separate, so a normal user's token never works on `/admin`.
- Login attempts, messages and requests are rate limited.
- Uploads are checked by their contents, not their name. The S3 bucket stays private.
- Blocked users can't see or message each other.

## Project structure

```text
cmd/
  api/              Handlers, middleware and routes
  migrate/          Database migrations and test data
internal/
  auth/             Login tokens
  chat/             Who is online, and sending live events
  db/               Database connection
  env/              Reading settings
  images/           Amazon S3
  mailer/           Emails and their templates
  ratelimiter/      Rate limiter
  store/            All SQL queries, and the Redis cache
docs/               Swagger files, made by swag
assets/             Images for this README
```

## Tests

```bash
go test ./cmd/... ./internal/...
```

To see the rate limiter work:

```bash
npx autocannon -r 22 -d 1 -c 1 --renderStatusCodes http://localhost:8080/v1/health
```

## Known limits

- The list of who is online is kept in memory, so live events work with one server. Running several would need Redis to pass events between them.
- Notifications reach people who have the app open. There are no push notifications yet.
- Photos keep their hidden details, which can include a GPS location. Remove them in the app before uploading.
