# BoonPlook Backend

Backend API written in Go, organized into controller, service, repository,
model, and DTO layers.

## Run

Set these variables in PowerShell before starting the API:

```powershell
$env:DATABASE_URL = "host=localhost user=postgres password=your-password dbname=boonplook port=5432 sslmode=disable"
$env:LINE_CHANNEL_ID = "your-line-login-channel-id"
$secretBytes = New-Object byte[] 32
[System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($secretBytes)
$env:JWT_SECRET = [Convert]::ToBase64String($secretBytes)
```

Create the `boonplook` database and `users` table first. Get the LINE channel ID
from LINE Developers, and use a private random value for `JWT_SECRET`. Do not
commit real credentials or secrets.

Run the API:

```sh
go run .
```

The server connects to PostgreSQL at startup and listens on `:8080`.

## Authentication API

`POST /api/auth/login` and `POST /api/auth/register` require a LINE ID token in
`Authorization: Bearer <LINE_ID_TOKEN>`. The backend verifies it with LINE and
checks that its LINE user ID matches `line_user_id` in the request body. On
success, the backend returns its own JWT, valid for 24 hours.

`POST /api/auth/login` body:

```json
{"line_user_id":"U1234..."}
```

If the LINE account is not registered, it returns `{"registered":false}`.

`POST /api/auth/register` body:

```json
{
  "line_user_id": "U1234...",
  "name": "Somchai Jaidee",
  "email": "a@b.com",
  "phone_number": "0812345678"
}
```

`GET /api/users/profile` requires the backend JWT:

```text
Authorization: Bearer <JWT>
```

`GET /api/users/{id}/profile` is public and does not require a JWT. It returns
only `user_id` and `name`; private contact and LINE account details are not
included.

`POST /api/auth/register` creates the profile. Use the same backend JWT to read,
update, or delete only the authenticated user's profile:

```text
GET    /api/users/profile
PUT    /api/users/profile
DELETE /api/users/profile
```

`PUT` replaces the editable profile fields and requires all three:

```json
{
  "name": "Somchai Jaidee",
  "email": "somchai@example.com",
  "phone_number": "0812345678"
}
```

`user_id` and `line_user_id` cannot be changed through the profile endpoint.
Successful deletion returns `204 No Content`.