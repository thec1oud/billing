# Getting Started

Gebeta Billing requires a few infrastructure components to operate correctly: **PostgreSQL**, **Redis**, and **RabbitMQ**. 

Because of these dependencies, **deploying via Docker Compose is the recommended and easiest method**. It spins up the Gebeta Billing application alongside all its required databases and queues in a single, isolated environment.

---

## Installation Steps

### 1. Requirements
*   [Docker](https://docs.docker.com/get-docker/) installed.
*   [Docker Compose](https://docs.docker.com/compose/install/) installed.

### 2. Download Docker Compose File
Grab the latest `docker-compose.yaml` from the repository. You can download it directly:

```bash
curl -O https://raw.githubusercontent.com/thec1oud/billing/main/docker-compose.yaml
```

*(Note: In a production environment, you should use `docker-compose.prod.yaml` which lacks debug ports and development overrides).*

### 3. Configuration
The Docker Compose file relies on an `.env` file for configuration. Create a new file named `.env` in the same directory:

```bash
# App Configuration
APP_ENV=development
APP_PORT=8080
ENABLE_DEV_ENDPOINTS=false
LOG_TARGETS=stdout
HTTP_READ_HEADER_TIMEOUT=5s
HTTP_READ_TIMEOUT=15s
HTTP_WRITE_TIMEOUT=30s
HTTP_IDLE_TIMEOUT=60s
SHUTDOWN_TIMEOUT=30s

# Database (PostgreSQL)
DB_HOST=app-db
DB_PORT=5432
DB_USER=billing_user
DB_PASSWORD=billing_password
DB_NAME=billing_db
DB_SSLMODE=disable

# Cache & Locking (Redis)
REDIS_HOST=app-redis
REDIS_PORT=6379
REDIS_PASSWORD=

# Event Broker (RabbitMQ)
RABBITMQ_HOST=app-rabbitmq
RABBITMQ_PORT=5672
RABBITMQ_MANAGEMENT_PORT=15672
RABBITMQ_DEFAULT_USER=rabbit_user
RABBITMQ_DEFAULT_PASS=rabbit_password
```

> [!NOTE] 
> The `DB_HOST`, `REDIS_HOST`, and `RABBITMQ_HOST` values should match the service names defined in your `docker-compose.yaml` (as shown above).
>
> Development-only invoice generation and fake payment routes are disabled by default. To enable them for local testing, set `ENABLE_DEV_ENDPOINTS=true`; do not enable this setting in production.
>
> `REDIS_PASSWORD` may be empty when Redis authentication is disabled. The S3 settings are only required when receipt object storage is initialized; custom S3-compatible endpoints also require an access key and secret.

### 4. Start the System
Run the following command in the directory containing your `docker-compose.yaml` and `.env` files:

```bash
docker compose up -d
```

**What happens next?**
1. Docker will download the necessary images for PostgreSQL, Redis, RabbitMQ, and the Gebeta Billing App.
2. The databases will initialize.
3. Once the Gebeta Billing app connects to PostgreSQL, **it will automatically run all necessary database migrations.** There are no manual SQL scripts to run.
4. The system will be available at `http://localhost:8080`.

---

## Verifying the Installation

To check that the process is alive, use `/health`. To check that PostgreSQL and RabbitMQ are ready, use:

```bash
curl http://localhost:8080/ready
```

The readiness endpoint returns 200 only when PostgreSQL and RabbitMQ are reachable.
