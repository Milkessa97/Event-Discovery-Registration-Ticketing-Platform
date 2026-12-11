# RabbitMQ Spike (`P0.6`)

Throwaway program to observe exchanges, queues, publisher confirms, manual acks, redelivery, TTL retries, and dead-letter queues in the RabbitMQ Management UI (`http://127.0.0.1:15672`, login from `.env`: `platform` / `platform_dev_password`).

## 1. Make sure Compose is up
```powershell
make up
```

## 2. Check 1 & 4: Good message + Publisher confirm
Terminal 1 (consumer):
```powershell
go run ./tools/rabbit-spike -mode consume
```
Terminal 2 (publisher):
```powershell
go run ./tools/rabbit-spike -mode publish -key spike.ok -body "hello-1"
```
Observe: publisher confirms immediately; consumer logs `acked key=spike.ok`.

## 3. Check 2: Forced failure -> 3 delayed retries -> DLQ
Keep the consumer running, then publish a failing key:
```powershell
go run ./tools/rabbit-spike -mode publish -key spike.fail -body "poison-1"
```
Observe in Terminal 1 and the Management UI (`Queues` tab):
- Attempts 1, 2, 3 Nack (`requeue=false`) -> message waits 2s each time in `spike.retry` -> returns to `spike.main`.
- After 3 retries (`deaths=3`), it lands in `spike.dlq` with header `x-failure-reason`.
- In the Management UI, open `spike.dlq` -> **Get messages** to inspect the headers (`x-death`, `x-failure-reason`).

## 4. Check 3: Crash before Ack -> Redelivery
Stop the consumer (Ctrl+C), then publish:
```powershell
go run ./tools/rabbit-spike -mode publish -key spike.ok -body "redeliver-me"
go run ./tools/rabbit-spike -mode crash-once
```
`crash-once` receives the message and exits without `Ack`ing. In the UI, `spike.main` still holds 1 `Ready` message. Start `go run ./tools/rabbit-spike -mode consume` and observe `redelivered=true`.

## 5. Check 5: Durable queues & persistent messages across RabbitMQ restart
With the consumer stopped:
```powershell
go run ./tools/rabbit-spike -mode publish -key spike.ok -body "survives-restart"
docker compose --env-file .env -f deploy/compose/docker-compose.yml restart rabbitmq
```
Wait for `rabbitmq` to become healthy, check `spike.main` still has 1 `Ready` message in the UI, then consume it with `go run ./tools/rabbit-spike -mode consume`.
