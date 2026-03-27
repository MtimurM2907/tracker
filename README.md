# Project Tracker API (мини-Jira)

Backend-приложение для управления проектами и задачами.

## Технологии

- **Go** 1.21 + **PostgreSQL** 15
- **sqlx** для работы с БД
- **JWT** (Access + Refresh токены)
- **Docker Compose**

## Быстрый старт

```bash
docker compose up --build
```

Приложение доступно на `http://localhost:8080`

## Быстрая проверка через консоль (PowerShell) + тестовые данные

Ниже — готовый набор команд для проверки основной функциональности (регистрация → логин → проекты → задачи → статусы → комментарии → история).

### Очистить БД

Если вы запускаете через Docker Compose, БД находится в контейнере `tracker_db`. Можно очистить данные так:

```powershell
& "C:\Program Files\Docker\Docker\resources\bin\docker.exe" exec tracker_db psql -U tracker -d tracker -c `
"TRUNCATE TABLE comments, task_history, tasks, projects, users RESTART IDENTITY CASCADE;"
```

### Тестовые данные

- Email: `user@test.com`
- Password: `123`
- Name: `User`
- Project name: `My Project`
- Task title: `Task 1`

При регистрации пользователь получает роль `viewer` по умолчанию. Для демонстрации сценария “member может писать” ниже роль второму пользователю выставляется через SQL в контейнере Postgres, после чего делается повторный логин (чтобы роль попала в JWT).

#### Подготовить переменные

```powershell
$base='http://localhost:8080'
$dockerExe='C:\Program Files\Docker\Docker\resources\bin\docker.exe'
$suffix=[guid]::NewGuid().ToString('N').Substring(0,8)

$viewerEmail="viewer+$suffix@test.com"; $viewerPass='123'; $viewerName="Viewer_$suffix"
$memberEmail="member+$suffix@test.com"; $memberPass='123'; $memberName="Member_$suffix"
```

#### Очистить БД

```powershell
& $dockerExe exec tracker_db psql -U tracker -d tracker -c `
"TRUNCATE TABLE comments, task_history, tasks, projects, users RESTART IDENTITY CASCADE;"
```

Ожидаемо: `TRUNCATE TABLE`.

#### Зарегистрировать 2 пользователей

```powershell
Invoke-RestMethod -Method Post -Uri "$base/auth/register" -ContentType 'application/json' `
  -Body (@{email=$viewerEmail;password=$viewerPass;name=$viewerName} | ConvertTo-Json -Compress)

Invoke-RestMethod -Method Post -Uri "$base/auth/register" -ContentType 'application/json' `
  -Body (@{email=$memberEmail;password=$memberPass;name=$memberName} | ConvertTo-Json -Compress)
```

Ожидаемо: `201 Created`.

#### Логин (получить access/refresh)

```powershell
$viewerLogin = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
  -Body (@{email=$viewerEmail;password=$viewerPass} | ConvertTo-Json -Compress)
$viewerAccess = $viewerLogin.access_token
$viewerRefresh = $viewerLogin.refresh_token

$memberLogin = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
  -Body (@{email=$memberEmail;password=$memberPass} | ConvertTo-Json -Compress)
$memberAccess = $memberLogin.access_token
```

Ожидаемо: `200 OK`.

#### Проверить refresh (`POST /auth/refresh`)

```powershell
Invoke-RestMethod -Method Post -Uri "$base/auth/refresh" -ContentType 'application/json' `
  -Body (@{refresh_token=$viewerRefresh} | ConvertTo-Json -Compress)
```

Ожидаемо: `200 OK` и новая пара `access_token`/`refresh_token`.

#### Проверить RBAC: viewer не может создавать проект

```powershell
Invoke-RestMethod -Method Post -Uri "$base/projects" -ContentType 'application/json' `
  -Headers @{Authorization="Bearer $viewerAccess"} `
  -Body (@{name='X';description='Y'} | ConvertTo-Json -Compress)
```

Ожидаемо: ошибка `403 Forbidden`.

#### Сделать второго пользователя `member` и перелогиниться

```powershell
& $dockerExe exec tracker_db psql -U tracker -d tracker -c `
"UPDATE users SET role='member' WHERE email='$memberEmail';"

$memberLogin2 = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
  -Body (@{email=$memberEmail;password=$memberPass} | ConvertTo-Json -Compress)
$memberAccess2 = $memberLogin2.access_token
```

Ожидаемо: `UPDATE 1` и `200 OK`.

#### Member создаёт проект и задачу

```powershell
$project = Invoke-RestMethod -Method Post -Uri "$base/projects" -ContentType 'application/json' `
  -Headers @{Authorization="Bearer $memberAccess2"} `
  -Body (@{name="Project_$suffix";description='Desc'} | ConvertTo-Json -Compress)
$projectId = $project.id

$task = Invoke-RestMethod -Method Post -Uri "$base/projects/$projectId/tasks" -ContentType 'application/json' `
  -Headers @{Authorization="Bearer $memberAccess2"} `
  -Body (@{title="Task_$suffix";description='D';status='todo';priority='high'} | ConvertTo-Json -Compress)
$taskId = $task.id
```

Ожидаемо: `201 Created` и заполненные `id`.

#### Смена статуса (должна появиться `status_changed` в истории)

```powershell
Invoke-RestMethod -Method Post -Uri "$base/tasks/$taskId/status" -ContentType 'application/json' `
  -Headers @{Authorization="Bearer $memberAccess2"} `
  -Body (@{status='in_progress'} | ConvertTo-Json -Compress)
```

Ожидаемо: `200 OK`.

#### Смена исполнителя (должна появиться `assignee_changed` в истории)

```powershell
$viewerMe = Invoke-RestMethod -Method Get -Uri "$base/me" -Headers @{Authorization="Bearer $viewerAccess"}
$viewerId = $viewerMe.id

Invoke-RestMethod -Method Put -Uri "$base/tasks/$taskId" -ContentType 'application/json' `
  -Headers @{Authorization="Bearer $memberAccess2"} `
  -Body (@{assignee_id=$viewerId} | ConvertTo-Json -Compress)
```

Ожидаемо: `200 OK`.

#### Проверить историю

```powershell
$hist = Invoke-RestMethod -Method Get -Uri "$base/tasks/$taskId/history" -Headers @{Authorization="Bearer $memberAccess2"}
$hist | Select-Object action, old_value, new_value, created_at
```

Ожидаемо: записи как минимум с `action`:
- `created`
- `status_changed`
- `assignee_changed`

### Регистрация

```powershell
Invoke-RestMethod -Method Post -Uri http://localhost:8080/auth/register `
  -ContentType "application/json" `
  -Body '{"email":"user@test.com","password":"123","name":"User"}'
```

Ожидаемо: `201 Created` и JSON с пользователем.

### Логин и сохранение токена

```powershell
$login = Invoke-RestMethod -Method Post -Uri http://localhost:8080/auth/login `
  -ContentType "application/json" `
  -Body '{"email":"user@test.com","password":"123"}'

$accessToken = $login.access_token
```

Ожидаемо: `200 OK` и JSON с `access_token` и `refresh_token`.

### Проверка `GET /me`

```powershell
Invoke-RestMethod -Method Get -Uri http://localhost:8080/me `
  -Headers @{ Authorization = "Bearer $accessToken" }
```

Ожидаемо: `200 OK` и данные текущего пользователя.

### Создать проект

```powershell
$project = Invoke-RestMethod -Method Post -Uri http://localhost:8080/projects `
  -ContentType "application/json" `
  -Headers @{ Authorization = "Bearer $accessToken" } `
  -Body '{"name":"My Project","description":"Description"}'

$projectId = $project.id
```

Ожидаемо: `201 Created`.

### Создать задачу

```powershell
$task = Invoke-RestMethod -Method Post -Uri "http://localhost:8080/projects/$projectId/tasks" `
  -ContentType "application/json" `
  -Headers @{ Authorization = "Bearer $accessToken" } `
  -Body '{"title":"Task 1","description":"Task desc","status":"todo","priority":"high"}'

$taskId = $task.id
```

Ожидаемо: `201 Created`.

### Сменить статус задачи

```powershell
Invoke-RestMethod -Method Post -Uri "http://localhost:8080/tasks/$taskId/status" `
  -ContentType "application/json" `
  -Headers @{ Authorization = "Bearer $accessToken" } `
  -Body '{"status":"in_progress"}'
```

Ожидаемо: `200 OK`.

### Комментарии

Создать комментарий:

```powershell
$comment = Invoke-RestMethod -Method Post -Uri "http://localhost:8080/tasks/$taskId/comments" `
  -ContentType "application/json" `
  -Headers @{ Authorization = "Bearer $accessToken" } `
  -Body '{"content":"Hello comment"}'
```

Получить комментарии:

```powershell
Invoke-RestMethod -Method Get -Uri "http://localhost:8080/tasks/$taskId/comments" `
  -Headers @{ Authorization = "Bearer $accessToken" }
```

### История изменений

```powershell
Invoke-RestMethod -Method Get -Uri "http://localhost:8080/tasks/$taskId/history" `
  -Headers @{ Authorization = "Bearer $accessToken" }
```

Ожидаемо: массив записей истории (`created`, `status_changed` и т.д.).


## Переменные окружения

| Переменная | По умолчанию |
|------------|--------------|
| `DB_HOST` | `localhost` |
| `DB_PORT` | `5432` |
| `DB_USER` | `tracker` |
| `DB_PASSWORD` | `tracker_pass` |
| `DB_NAME` | `tracker` |
| `JWT_SECRET` | `super-secret-jwt-key` |
| `JWT_ACCESS_EXPIRY` | `15m` |
| `JWT_REFRESH_EXPIRY` | `168h` |
| `SERVER_PORT` | `8080` |

## Роли

| Роль | Права |
|------|-------|
| `admin` | Полный доступ |
| `member` | Создание/редактирование |
| `viewer` | Только чтение |

## Тестирование

```bash
go test ./tests/... -v
```
