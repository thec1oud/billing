# Getting Started

Gebeta Billing requires **PostgreSQL**, **Redis**, and **RabbitMQ**. Local receipt storage also runs **MinIO**.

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
curl -O https://raw.githubusercontent.com/thec1oud/billing/main/.env.example
```

*(Note: In a production environment, you should use `docker-compose.prod.yaml` which lacks debug ports and development overrides).*

### 3. Configuration
The Compose file has local-development defaults, so `docker compose up` works without an `.env` file. To customize them, copy the example:

```bash
cp .env.example .env
```

The example values use the Compose service names (`app-db`, `app-redis`, and `app-rabbitmq`) and local-only credentials. MinIO and its `local-receipts` bucket start automatically for local receipt storage.

> [!NOTE]
> Development-only invoice generation and fake payment routes are disabled by default. To enable them for local testing, set `ENABLE_DEV_ENDPOINTS=true`; do not enable this setting in production.
>
> `RECEIPT_WEBHOOK_URL` is optional for local startup. If it is unset, receipts are uploaded to MinIO but webhook delivery is skipped with a warning. Set it to a URL reachable from the billing container to enable delivery. Production deployments must configure `RECEIPT_WEBHOOK_URL` and real S3 credentials, bucket, and region; the production Compose override rejects missing values and does not use MinIO.

### 4. Start the System
Run the following command in the directory containing your `docker-compose.yaml` and `.env` files:

```bash
docker compose up -d
```

**What happens next?**
1. Docker will download the necessary images for PostgreSQL, Redis, RabbitMQ, MinIO, and the Gebeta Billing App.
2. The databases will initialize.
3. Once the Gebeta Billing app connects to PostgreSQL, **it will automatically run all necessary database migrations.** There are no manual SQL scripts to run.
4. The system will be available at `http://localhost:8080`.

---

## Verifying the Installation

To verify the system is running correctly, you can hit the health check endpoint:

```bash
curl http://localhost:8080/health
```

If everything is wired up correctly, you should receive a 200 OK response indicating that the application is successfully connected to PostgreSQL, Redis, and RabbitMQ.
