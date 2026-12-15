# Trip Service

Сервис поездок TripGo. HTTP остаётся. Рядом слушает gRPC с теми же сценариями, завершение поездки публикует `TripCompletedEvent`, а команды из брокера создают поездки. Опрос устаревших координат идёт через тот же пул воркеров, Push Service вызывается по gRPC.

Модуль: `github.com/kodmiq/TripGo-Avito-`.

## Что нужно заранее

- Go 1.26
- `golangci-lint` v2
- `tripgoctl` и запущенный Docker
- В корне лежит `environment.toml` (`lab = 4`, компоненты `postgres`, `observability`, `push` и `redpanda`)
- `protoc` в `PATH`: его вызывает `make generate`

## Запуск

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect

make migrate
make run
```

`make run` читает `.env.example`, затем перекрывает его файлом `.env`, который создаёт `tripgoctl`. Адреса и пароль базы в код не зашиты. Если сервис пишет, что обязательная переменная не задана, скопируйте её из `.env.example` в `.env`.

Остановить процесс: `Ctrl+C` или `SIGTERM`. В пределах одного `SHUTDOWN_TIMEOUT` сервис останавливает HTTP, закрывает подписки на координаты и затем gRPC (`GracefulStop`, а если бюджет истёк — `Stop`), затем сканер и consumer (текущее сообщение дорабатывается), затем закрывает клиент Push Service, продюсера, consumer-группу, телеметрию и пул. Если не уложился, в лог пишется ошибка и процесс выходит. Недоступный коллектор трейсов старт не останавливает: экспорт идёт в фоне.

## Переменные окружения

Сервис читает эти переменные. Пустое значение, ноль или таймаут `0s` — процесс не стартует.

| Переменная | Пример | Зачем |
|---|---|---|
| `HTTP_ADDR` | `:8080` | адрес HTTP-сервера |
| `GRPC_ADDR` | `:9091` | адрес gRPC-сервера |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | `10s` | бюджет остановки |
| `HTTP_READ_TIMEOUT` | `5s` | `ReadTimeout` |
| `HTTP_READ_HEADER_TIMEOUT` | `2s` | `ReadHeaderTimeout` |
| `HTTP_WRITE_TIMEOUT` | `10s` | `WriteTimeout` |
| `HTTP_IDLE_TIMEOUT` | `60s` | `IdleTimeout` |
| `DATABASE_URL` | из `tripgoctl` | строка подключения PostgreSQL |
| `DATABASE_MAX_CONNS` | `10` | размер пула |
| `DATABASE_MIN_CONNS` | `2` | минимум соединений |
| `DATABASE_MAX_CONN_LIFETIME` | `30m` | время жизни соединения |
| `DATABASE_CONNECT_TIMEOUT` | `5s` | таймаут подключения и `/ready` |
| `DATABASE_QUERY_TIMEOUT` | `3s` | таймаут каждого запроса к базе |
| `IDEMPOTENCY_TTL` | `24h` | сколько хранить `Idempotency-Key` |
| `OTEL_SERVICE_NAME` | `trip-service` | `service.name` в ресурсе телеметрии |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://localhost:4318` | базовый адрес коллектора, путь сигнала SDK дописывает сам |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` | `http/protobuf` или `grpc` |
| `OTEL_RESOURCE_ATTRIBUTES` | `service.namespace=tripgo,deployment.environment=local` | пары `key=value` через запятую |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | `always_on`, `always_off`, `parentbased_always_on`, `parentbased_always_off` |
| `POSITION_CHECK_INTERVAL` | `30s` | период сканера. Это же пауза между повторными пушами по одной поездке |
| `POSITION_STALE_AFTER` | `60s` | поездка попадает в выборку, если с последней координаты (или с `started_at`) прошло больше этого срока |
| `POSITION_WORKERS` | `4` | фиксированное число воркеров |
| `POSITION_QUEUE_SIZE` | `100` | ёмкость очереди |
| `POSITION_SCAN_BATCH_SIZE` | `100` | сколько строк сканер читает за один запрос |
| `PUSH_GRPC_ADDR` | из `tripgoctl` | адрес gRPC Push Service, одно соединение на процесс |
| `PUSH_REQUEST_TIMEOUT` | `1s` | таймаут одного вызова Push Service, через `context.WithTimeout` |
| `BROKER_BROKERS` | `localhost:19092` | адреса брокера через запятую |
| `BROKER_TIMEOUT` | `3s` | таймаут публикации, чтения лага и пауза после ошибки `Poll` |
| `TRIP_EVENTS_TOPIC` | `trip.events.v1` | топик `TripCompletedEvent` |
| `TRIP_COMMANDS_TOPIC` | `trip.commands.v1` | топик `CreateTripCommand` |
| `TRIP_COMMANDS_DLQ_TOPIC` | `trip.commands.v1.dlq` | топик ядовитых команд. Сервис его не создаёт, только пишет |
| `CONSUMER_GROUP` | `trip-service` | группа consumer'а команд |

`PUSH_HTTP_URL` сервис больше не читает: HTTP-клиент Push Service удалён, вызов идёт только по gRPC. `PUSH_ADMIN_URL` тоже не читается, им задерживают заглушку вручную. Переменные лабораторной работы 5 в `.env.example` лежат заранее и процессом не читаются. Имена переменных переименовывать нельзя.

## Команды

| Команда | Что делает |
|---|---|
| `make generate` | `oapi-codegen` и `protoc`. Плагины `protoc-gen-go` и `protoc-gen-go-grpc` берутся через `go tool`. Результат в `internal/generated`, руками не правится |
| `make migrate` | накатывает миграции |
| `make migrate-down` | откатывает одну последнюю миграцию |
| `make migrate-reset` | откатывает все миграции |
| `make run` | запускает сервис |
| `make test` | unit-тесты с `-race`; в конце печатает покрытие `domain` и `usecase` |
| `make test-integration` | PostgreSQL и Kafka (`apache/kafka:4.1.2`) через testcontainers, тег `integration`. Покрыты репозитории и consumer команд |
| `make lint` | `golangci-lint run ./...` |
| `make docker-build` | собирает образ `trip-service:lab1` |

Сгенерированные файлы коммитятся и руками не правятся.

## Ручки

| Метод | Путь | Успех |
|---|---|---|
| `POST` | `/api/v1/trips` | `201` и заголовок `Location` |
| `GET` | `/api/v1/trips/{tripId}` | `200` |
| `POST` | `/api/v1/trips/{tripId}/finish` | `200` |
| `POST` | `/api/v1/trips/{tripId}/positions` | `201` |
| `GET` | `/api/v1/trips/{tripId}/positions` | `200`, все точки по `recorded_at`, затем по `id` |
| `GET` | `/health` | `200`, в базу не ходит |
| `GET` | `/ready` | `200`, если база доступна, иначе `503` |

`/health` и `/ready` отвечают `application/json`: `{"status":"ok"}` или `{"status":"unavailable"}`.

Ошибки бизнес-ручек — `application/problem+json`:

| HTTP | `code` | Когда |
|---|---|---|
| 400 | `invalid_request` | плохое тело, `tripId` не UUID, координаты вне диапазона или `recorded_at` в будущем больше чем на минуту |
| 404 | `trip_not_found` | поездки нет |
| 409 | `driver_busy` | у водителя уже есть активная поездка |
| 409 | `trip_completed` | поездка уже завершена |
| 409 | `idempotency_conflict` | тот же `Idempotency-Key`, но другое тело |
| 500 | `internal_error` | всё остальное, подробности только в логе |

## gRPC

Сервис `tripgo.trip.v1.TripService` слушает `GRPC_ADDR` параллельно с HTTP. Методы вызывают те же usecase. Proto-типы остаются в gRPC-слое, в домен и usecase не попадают. `Idempotency-Key` у gRPC-создания нет: `Create` вызывается без ключа.

| Метод | Успех |
|---|---|
| `CreateTrip` | поездка |
| `GetTrip` | поездка |
| `FinishTrip` | завершённая поездка |
| `AddPosition` | сохранённая точка, поездка снимается с очереди пушей |
| `ListPositions` | точки по `recorded_at`, затем по `id`. `from`, `to` и `limit` применяются здесь, usecase списка не менялся |
| `WatchTripPositions` | серверный поток. Клиент получает координаты этой поездки по мере сохранения, старые точки не догоняются |

`WatchTripPositions` смотрит на поездку по `trip_id`. Перед подпиской поездка читается тем же usecase, что и `GetTrip`: нет поездки — `NOT_FOUND`, уже `completed` — поток сразу закрывается с `OK`. Подписка, пришедшая после завершения, тоже закрывается сразу, а не ждёт отключения клиента. Точку публикуют и HTTP, и gRPC: сохранение идёт в тот же usecase, а уже потом рассылается подписчикам. У каждого подписчика свой буфер на 16 точек. Кто не успевает читать, получает `RESOURCE_EXHAUSTED` и должен подписаться заново; остальные этот `Publish` не ждут. Поток закрывается с `OK`, когда поездку завершили, когда клиент отвалился и когда сервис останавливается. На остановке подписки закрываются до `GracefulStop`, иначе поток держал бы сервер. Ошибочный `Finish` подписчиков не снимает. На отключившегося клиента горутина не остаётся: цикл чтения сидит в самом вызове gRPC.

Включены health (`grpc.health.v1`, сервисы `""` и `tripgo.trip.v1.TripService`) и reflection. Для унарных вызовов и для потоков цепочка одна: логирование, метрики, затем `recover`, чтобы паника попала и в лог `rpc handled`, и в `rpc.server.duration`. `INTERNAL` пишется один раз, в этом логе, вместе с причиной. Трассировка — stats handler `otelgrpc` с пропагатором W3C TraceContext. Свой histogram `rpc.server.duration` пишется interceptor'ом (`rpc.method`, `rpc.grpc.status_code`), meter у `otelgrpc` пустой, чтобы длительность не считалась дважды.

Коды собирает одна функция, `internal/grpc/status.From`. Для `INTERNAL` клиенту уходит `internal error`, причина только в логе.

| Доменная ошибка | gRPC | HTTP |
|---|---|---|
| валидация | `INVALID_ARGUMENT` | `400` |
| `ErrTripNotFound` | `NOT_FOUND` | `404` |
| `ErrTripCompleted` | `FAILED_PRECONDITION` | `409` |
| `ErrDriverBusy` | `ALREADY_EXISTS` | `409` |
| `ErrIdempotencyConflict` | `ALREADY_EXISTS` | `409` |
| всё остальное | `INTERNAL` | `500` |

Клиент Push Service — один `grpc.ClientConn` на процесс. Вызов `SendPush` с `PUSH_KIND_REQUEST_POSITION`. `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `RESOURCE_EXHAUSTED` различимы в тексте ошибки и в `rpc.client.duration` по `rpc.grpc.status_code`. Интерфейс `RequestPosition`, usecase и пул воркеров не менялись.

## События и команды

Оба топика — JSON. Время в теле — RFC3339Nano, UTC. Неизвестные поля команды игнорируются. Топики создаёт окружение.

| | `trip.events.v1` | `trip.commands.v1` |
|---|---|---|
| Кто пишет | этот сервис при успешном `Finish` | руками, через Redpanda Console |
| Кто читает | внешние потребители | этот сервис, группа `trip-service` |
| Сообщение | `TripCompletedEvent` | `CreateTripCommand` |
| Ключ | `trip_id` | `driver_id` |
| DLQ | нет | `trip.commands.v1.dlq` |

Ключ `driver_id` складывает команды одного водителя в одну партицию. Внутри партиции они идут по порядку, поэтому повтор и новая команда на занятого водителя не обгоняют друг друга.

Заголовки события: `event_type=trip.completed`, `event_id` (тот же UUID, что в теле), `content-type=application/json`, плюс `traceparent` спана `publish`. Тело: `event_id`, `event_type`, `trip_id`, `user_id`, `driver_id`, `price` (`int64`), `started_at`, `finished_at`, `occurred_at`.

Команда: `command_id`, `user_id`, `driver_id`, `start_point`, `end_point`, `price`, `issued_at` (RFC3339Nano). Пример и поля — в `contracts/events/README.md`.

Продюсер и consumer — разные клиенты. Продюсер не вступает в группу. Consumer читает с начала топика (`AtStart`), автокоммит выключен, ребаланс блокируется на время `Poll`. Партиции одного опроса обрабатываются параллельно, записи одной партиции — подряд. Спан `consume` — ребёнок `publish`, если в записи есть `traceparent`.

### Где теряется `TripCompletedEvent`

Завершение поездки коммитится в PostgreSQL, и только потом вызывается `ProduceSync`. Это разные операции. Публикация идёт на контексте без отмены клиентского запроса и со своим `BROKER_TIMEOUT`: если клиент отвалился сразу после коммита, событие из-за этого не отменяется. Если процесс упадёт после коммита и до подтверждения брокера, или брокер вернёт ошибку, поездка уже `completed`, а события в `trip.events.v1` нет. Клиент HTTP всё равно получает `200`, gRPC — поездку: ошибка публикации пишется в лог уровнем `Error` и в `tripgo.events.published{event_type=trip.completed,result=error}`. Отката поездки нет. Закрывает это transactional outbox, это следующая работа.

### Как consumer разбирает команду

Оффсет коммитится только после успеха, повтора или успешной записи в DLQ. Сама команда повторно не обрабатывается. Запись в DLQ и коммит оффсета при ошибке брокера повторяются, пока не получатся или пока сервис не останавливают.

| Что случилось | Куда | Оффсет | Метрика |
|---|---|---|---|
| поездка создана, `command_id` записан в той же транзакции | никуда | коммит | `tripgo.commands.consumed{result=ok}` |
| `command_id` уже в `processed_commands`, в том числе гонка вставки | никуда, вторая поездка откатывается | коммит | `result=duplicate` |
| битый JSON, пустое тело, валидация | DLQ, `dlq.reason=invalid_message` или `validation` | коммит после записи в DLQ | `result=dlq` |
| новый `command_id`, водитель уже занят | DLQ, `dlq.reason=driver_busy` | коммит после записи в DLQ | `result=dlq` |
| DLQ не принял запись | остаётся в партиции | не коммитится, публикация повторяется. При остановке партиция перематывается на этот оффсет, непрочитанный хвост батча не теряется | не увеличивается, пока запись не принята |
| ошибка коммита | сообщение придёт снова | не коммитится, коммит повторяется. При остановке партиция перематывается на этот оффсет | уже записана |

`processed_commands` — inbox: `command_id`, `trip_id`, `processed_at`. Вставка `ON CONFLICT DO NOTHING` в том же `TxManager.Do`, что и создание поездки. Повторная доставка поэтому не становится `driver_busy` и не уезжает в DLQ. Новая команда на занятого водителя — конфликт, она в DLQ.

В DLQ копируются ключ и тело. Добавляются заголовки `dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at`. В лог пишется `command sent to dlq` уровнем `Error`.

Остановка отменяет `Poll`. Сообщение, которое уже обрабатывается, дочитывается на контексте без отмены. Оставшиеся записи батча не коммитятся: партиция перематывается на первый необработанный оффсет, и следующий `Poll` читает их снова.

Метрики брокера: `messaging.publish.duration`, `tripgo.events.published{event_type,result=ok|error}`, `tripgo.commands.consumed{result=ok|duplicate|dlq}`, `tripgo.consumer.lag`. Лаг читается у группы. Если брокер не ответил, в лог пишется `Warn`, а точка на графике не обновляется: ноль означал бы, что всё прочитано.

`Idempotency-Key` необязателен. Без него создание работает как раньше и отвечает `201`. Ключ присылает клиент, это UUID. Сервис хранит его `IDEMPOTENCY_TTL` (по умолчанию 24 часа), потом тот же ключ можно использовать для новой поездки.

| Запрос | Ответ |
|---|---|
| первый с этим ключом | `201`, поездка создана |
| повтор с тем же ключом и тем же телом | `200` и та же поездка, вторая не создаётся |
| тот же ключ и другое тело, пока ключ жив | `409 idempotency_conflict` |
| ключ не UUID | `400 invalid_request` |

## Как проверить

Адрес ниже — `:8080`. Если `tripgoctl connect` показывает другой порт, подставьте его.

```bash
make migrate
make run
```

В другом терминале:

```bash
# живой процесс, без базы
curl -sS -D- localhost:8080/health

# база доступна
curl -sS -D- localhost:8080/ready

export USER_ID=5cb72c04-7650-45c9-a79b-bcdba0631e0c
export DRIVER_ID=$(uuidgen | tr '[:upper:]' '[:lower:]')

curl -sS -D- -X POST localhost:8080/api/v1/trips \
  -H 'content-type: application/json' \
  -d "{\"user_id\":\"$USER_ID\",\"driver_id\":\"$DRIVER_ID\",\"start_point\":{\"latitude\":59.9398,\"longitude\":30.3146},\"end_point\":{\"latitude\":59.9290,\"longitude\":30.3626},\"price\":1450}"

# тот же водитель ещё раз — 409 driver_busy
# подставьте id из ответа
curl -sS -D- localhost:8080/api/v1/trips/$TRIP_ID
curl -sS -D- -X POST localhost:8080/api/v1/trips/$TRIP_ID/finish
# повторное завершение — 409 trip_completed
curl -sS -D- -X POST localhost:8080/api/v1/trips/$TRIP_ID/finish

# не UUID — 400 invalid_request
curl -sS -D- localhost:8080/api/v1/trips/not-a-uuid

# нет такой поездки — 404
curl -sS -D- -X POST localhost:8080/api/v1/trips/1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111/finish
```

Откат миграций и повторный накат:

```bash
make migrate-reset
make migrate
```

`/ready` при остановленной базе. Сервис не останавливать:

```bash
tripgoctl environment stop
curl -sS -D- localhost:8080/ready    # 503 {"status":"unavailable"}
curl -sS -D- localhost:8080/health   # 200 {"status":"ok"}
tripgoctl environment start
curl -sS -D- localhost:8080/ready    # снова 200
```

Если после `environment start` порт базы изменился, перезапустите `make run`.

Остановка по сигналу:

```bash
kill -TERM "$(pgrep -x trip-service | head -n1)"
```

В логе будет `shutdown signal received`, затем `shutdown complete`. Процесс должен выйти быстрее, чем `SHUTDOWN_TIMEOUT`.

Двадцать одновременных созданий на одного водителя. Ровно один ответ `201`, остальные `409`:

```bash
DRIVER_ID=$(uuidgen | tr '[:upper:]' '[:lower:]')
cat > /tmp/trip.json <<EOF
{"user_id":"$USER_ID","driver_id":"$DRIVER_ID","start_point":{"latitude":59.9398,"longitude":30.3146},"end_point":{"latitude":59.9290,"longitude":30.3626},"price":1450}
EOF

seq 20 | xargs -P20 -I{} curl -s -o /dev/null -w '%{http_code}\n' \
  -X POST localhost:8080/api/v1/trips \
  -H 'content-type: application/json' \
  -d @/tmp/trip.json | sort | uniq -c
```

Идемпотентность. Повтор отдаёт `200` и тот же `id`. Другая цена с тем же ключом — `409`.

```bash
KEY=$(cat /proc/sys/kernel/random/uuid)
DRIVER_ID=$(cat /proc/sys/kernel/random/uuid)
BODY='{"user_id":"'"$USER_ID"'","driver_id":"'"$DRIVER_ID"'","start_point":{"latitude":59.9398,"longitude":30.3146},"end_point":{"latitude":59.9290,"longitude":30.3626},"price":1450}'

curl -sS -D- -X POST localhost:8080/api/v1/trips \
  -H 'content-type: application/json' -H "Idempotency-Key: $KEY" -d "$BODY"
curl -sS -D- -X POST localhost:8080/api/v1/trips \
  -H 'content-type: application/json' -H "Idempotency-Key: $KEY" -d "$BODY"
```

Двадцать параллельных запросов с одним новым ключом и одним телом: один `201`, остальные `200`, в базе одна поездка.

```bash
KEY=$(cat /proc/sys/kernel/random/uuid)
DRIVER_ID=$(cat /proc/sys/kernel/random/uuid)
BODY='{"user_id":"'"$USER_ID"'","driver_id":"'"$DRIVER_ID"'","start_point":{"latitude":59.9398,"longitude":30.3146},"end_point":{"latitude":59.9290,"longitude":30.3626},"price":1450}'
seq 20 | xargs -P20 -I{} curl -s -o /dev/null -w '%{http_code}\n' \
  -X POST localhost:8080/api/v1/trips \
  -H 'content-type: application/json' -H "Idempotency-Key: $KEY" \
  -d "$BODY" | sort | uniq -c
```

Два одновременных завершения. Один `200`, один `409`, `finished_at` один:

```bash
seq 2 | xargs -P2 -I{} curl -s -o /dev/null -w '%{http_code}\n' \
  -X POST localhost:8080/api/v1/trips/$TRIP_ID/finish | sort | uniq -c
```

Атомарность создания. В `insertTrip` временно верните ошибку сразу после вставки в `trips` и до вставки в журнал, соберите сервис и создайте поездку. Ответ будет `500`. В таблицах `trips` и `idempotency_keys` этой поездки не останется: транзакция откатилась. Верните код назад.

Тесты:

```bash
make test                 # -race, покрытие domain и usecase
make test-integration     # нужен Docker
make lint
```

`make test` интеграционные тесты не запускает: у них тег `integration`.

gRPC, порт из `GRPC_ADDR` (в примере `:9091`):

```bash
grpcurl -plaintext localhost:9091 list
grpcurl -plaintext -d '{"trip_id":"'"$TRIP_ID"'"}' localhost:9091 tripgo.trip.v1.TripService/GetTrip
```

Команду кладут в Redpanda Console (`tripgoctl connect`). Ключ — `driver_id`, тело — `CreateTripCommand` из `contracts/events/README.md`. Повтор с тем же `command_id` вторую поездку не создаёт. Битый JSON и новая команда на занятого водителя появляются в `trip.commands.v1.dlq` с заголовками `dlq.*`. Событие после `finish` — в `trip.events.v1`, ключ `trip_id`.

```bash
rpk topic consume trip.events.v1 --num 1 --brokers "$BROKER_BROKERS"
rpk topic consume trip.commands.v1.dlq --num 1 --brokers "$BROKER_BROKERS"
```

## Архитектура

Зависимости направлены внутрь. Транспорт и репозитории знают про usecase, usecase знает про домен, домен не импортирует `net/http`, `chi`, `pgx`, `squirrel` и OpenTelemetry. Это же правило для домена и usecase проверяет `depguard` в `make lint`.

| Слой | Где | От кого зависит |
|---|---|---|
| вход | `cmd/service` | только `config` и `container`: читает окружение, запускает HTTP и gRPC, по сигналу останавливает оба, затем фон |
| сборка | `internal/container` | единственное место, где создаются пул, телеметрия, репозитории, usecase, клиент Push Service, продюсер, consumer и пул воркеров |
| транспорт | `internal/http`, `internal/grpc` | usecase через интерфейс в `contract.go` своей ручки. `repository` и `infra` отсюда не импортируются |
| сценарий | `internal/usecase/trip/{create,get,finish,addposition,listpositions}` | домен и узкие интерфейсы репозитория, транзакции, часов, идентификаторов, метрик |
| фон | `internal/worker/positions`, `internal/consumer/tripcommands` | очередь и пул; группа команд. Интерфейс Push Service объявлен у воркера, реализация — в `internal/gateway/push`. Интерфейсы consumer'а объявлены в его пакете |
| правила | `internal/domain/trip` | ни от какого другого пакета сервиса. Переход `active → completed` — метод `Finish` |
| данные | `internal/repository` | SQL и модель. Реализует интерфейсы, которые объявил usecase |
| внешний мир | `internal/infra` | пул pgx, менеджер транзакций, клиенты Kafka, OpenTelemetry и `slog` |

Структуры, которые ходят между слоями, лежат в `internal/model`. Ошибки домена — в `internal/domain/trip`. В HTTP их переводит одна функция, `internal/http/domainerror.Problem`. Текст ошибки базы в ответ не попадает.

Интерфейсы объявляет потребитель, в своём `contract.go`, и они неэкспортируемые: пакету нужно описать, что он требует, а не что умеет чужая реализация. Моки генерирует `mockgen` в `mocks_test.go` того же каталога, пакет тестов — `*_test`. Тест снаружи пакета может передать мок в конструктор, потому что параметр — неэкспортируемый интерфейс, а не именованный тип мока.

Порядок middleware: `Recover`, затем `Tracing`, `Logging`, `Metrics`, затем роутер. В лог запроса попадают шаблон маршрута, статус и длительность. `trace_id` и `span_id` добавляет обработчик логгера, если запись сделана внутри спана. В `http.route` кладётся шаблон chi, например `/api/v1/trips/{tripId}`, а не идентификатор поездки. Счётчики `tripgo.trips.created` и `tripgo.trips.completed` увеличиваются после успешного коммита, не при повторе идемпотентного запроса. `tripgo.trips.active` — наблюдаемая величина, её считает `CountActive` в момент сбора.

От дерева в задании есть три добавки, все по тем же двум правилам — пакет на действие и инфраструктура отдельно от правил:

- `internal/http/health` и `internal/http/ready` — пробы из первой работы, отдельные ручки.
- `internal/repository/idempotency` — хранение ключа идемпотентности, это не сценарий поездки.
- `internal/repository/command` — inbox `processed_commands`.
- `internal/grpc` и `internal/consumer/tripcommands` — второй транспорт и чтение команд. Сценарии поездки те же.
- точка входа — `cmd/service`, как в дереве этой работы.

Сгенерированные HTTP-типы и protobuf лежат в `internal/generated` и исключены из линтера: этот код не пишется руками.

## Опрос устаревших поездок

Пока поездка `active`, устройство шлёт координаты. Если их давно не было, сервис сам просит точку через Push Service. На каждую поездку горутина не заводится: активных поездок планируются десятки тысяч, и таймер на поездку столько горутин не переживёт.

```
тикер
  → сканер (один запрос за порцией, из БД)
    → очередь с приоритетом, ёмкость POSITION_QUEUE_SIZE
      → POSITION_WORKERS воркеров
        → gRPC Push Service, kind = REQUEST_POSITION
```

Сканер — одна горутина с периодом `POSITION_CHECK_INTERVAL`. Пока тик не закончился, следующий не стартует. Выборка идёт из PostgreSQL, в памяти список поездок не хранится. В неё попадают только `active`, у которых `COALESCE(last_position_at, started_at)` старше `POSITION_STALE_AFTER`. Порог вычитается в SQL. Порции по `POSITION_SCAN_BATCH_SIZE` продолжаются ключом `(silent_since, id)`, без `OFFSET`: одинаковое время на границе порции не теряет строку и не читает её дважды. Первый `dropped` на тике останавливает чтение, следующий тик снова начинается с самых старых.

Очередь — не канал. Воркер всегда берёт поездку, которая молчит дольше всех (`last_position_at`, а если координат не было — `started_at`). Одна поездка не стоит в очереди дважды: это map под тем же мьютексом, что и куча. Сканер, воркеры и хендлер координаты берут этот мьютекс. Когда координата сохранилась, хендлер удаляет поездку из очереди, и в Push Service запрос не уходит.

Если очередь полна, новая поездка сравнивается с самой свежей в ней. Молчит дольше — занимает её место, вытесненная считается `dropped`. Свежее всех — дропается сама. Постановка не блокируется: медленный Push Service не останавливает сканер и HTTP. Поездка не пропадает: на следующем тике она снова в выборке, если координата так и не пришла. Период тикера и есть пауза между повторными пушами, отдельная отметка об отправке не хранится.

Воркеров ровно `POSITION_WORKERS`, горутина на задачу не создаётся. Вызов Push Service идёт по уже открытому gRPC-соединению с таймаутом `PUSH_REQUEST_TIMEOUT`, одна попытка. Воркер пишет `Warn` и берёт следующую задачу.

Остановка по `SIGINT`/`SIGTERM` в пределах одного `SHUTDOWN_TIMEOUT`:

1. HTTP перестаёт принимать запросы и дожидается текущих.
2. Подписки на координаты закрываются, затем gRPC перестаёт принимать вызовы (`GracefulStop`).
3. Сканер останавливается, новые задачи не появляются. Воркеры дорабатывают очередь.
4. Consumer дочитывает текущую команду и выходит.
5. Закрываются группа, продюсер, клиент Push Service, телеметрия и пул БД.

Метрики: `tripgo.positions.saved`, `tripgo.stale_checks{result=queued|duplicate|dropped}`, `tripgo.stale_checks.rows_read`, `tripgo.position_requests.queue.size`, `tripgo.position_requests.workers.active`, `tripgo.position_requests{result=success|error|cancelled}`, `tripgo.position_requests.duration`. Спан `position.request` связан со спаном проверки ссылкой, не как ребёнок: обработка переживает тик.

Проверка. Создать поездку и не слать координаты. Через `POSITION_STALE_AFTER` в `tripgoctl environment logs push-service` появляется `REQUEST_POSITION`, не чаще одного раза за `POSITION_CHECK_INTERVAL`. Если слать координаты каждые 5 секунд, команд не будет.

```bash
while true; do
  curl -sS -X POST localhost:8080/api/v1/trips/$TRIP_ID/positions \
    -H 'content-type: application/json' \
    -d "{\"coordinates\":{\"latitude\":59.93,\"longitude\":30.33},\"recorded_at\":\"$(date -u +%FT%TZ)\"}" > /dev/null
  sleep 5
done
```

Задержка заглушки не должна останавливать сканер и ручки. После проверки сбросить её в ноль:

```bash
curl -fsS -X POST "$PUSH_ADMIN_URL/admin/behaviour" \
  -H 'content-type: application/json' -d '{"latency_ms":5000}'
curl -fsS -X POST "$PUSH_ADMIN_URL/admin/behaviour" \
  -H 'content-type: application/json' -d '{"latency_ms":0}'
```

## Решения

**Уровень изоляции — Read Committed.** Запрет второй активной поездки держит частичный уникальный индекс `trips_one_active_driver_idx` по `driver_id WHERE status = 'active'`. Он работает в Read Committed: второй `INSERT` получает `23505`, и это `driver_busy`, а не `500`. Repeatable Read или Serializable тут не нужны и добавили бы ошибки сериализации, которые всё равно пришлось бы повторять. Индекс они не заменяют.

**Завершение.** `UPDATE ... WHERE id = $1 AND status = 'active'`. Между проверкой и записью нет окна в коде. Второй параллельный `finish` ждёт блокировку строки, после коммита первого не находит активную строку и получает `409 trip_completed`. `finished_at` не перезаписывается. Если строк ноль, отдельный `SELECT` отличает «нет поездки» от «уже завершена».

**Менеджер транзакций.** `Do` открывает транзакцию и кладёт её в `context`. Репозиторий берёт из контекста транзакцию, а если её нет — пул. В метод репозитория транзакция не передаётся. `nil` из функции — `COMMIT`, ошибка или паника — `ROLLBACK`, паника пробрасывается дальше. Вложенный `Do` не открывает вторую транзакцию и не делает свой `COMMIT`: это делает только внешний вызов. Создание поездки — один `Do`: при наличии ключа сначала `INSERT` в `idempotency_keys`, затем в `trips` и `trip_status_history`. Внешний ключ на поездку отложен до конца транзакции, поэтому ключ можно записать раньше строки поездки. Если журнал не записался, откатываются и поездка, и ключ.

**Идемпотентность.** Тело сравнивается по полям запроса, а не по сырому JSON: другой порядок полей и пробелы не считаются другим телом. Хеш — SHA-256. От гонки защищает первичный ключ `idempotency_keys`: второй параллельный `INSERT` ждёт коммит первого и получает `23505`. Проигравший откатывает свою поездку и читает уже сохранённую. Истёкшая строка удаляется только если у неё тот же `expires_at`, который увидел запрос, и в той же транзакции, где создаётся новая поездка.

**Зачем `/ready` отдельно от `/health`.** `/health` отвечает, пока жив процесс, и не зависит от базы: оркестратор не должен перезапускать контейнер из-за короткого сбоя PostgreSQL. `/ready` проверяет базу и при отказе отдаёт `503`, чтобы в процесс не шли новые запросы.

## Образ

`deploy/Dockerfile` собирает сервис в Alpine, а в итоговый образ кладёт только статический бинарь. База образа — `gcr.io/distroless/static-debian12:nonroot`, процесс запускается как `nonroot`, не как root. Исходников, Go toolchain и `.env` в итоговом образе нет. `.dockerignore` не пускает в контекст сборки `.git`, `.env`, `.tripgo` и тесты.

Размер итогового образа: **21.3 MB** (`docker images trip-service:lab1`).

Рядом с PostgreSQL из `tripgoctl`. `localhost` внутри контейнера — не хост, поэтому в `DATABASE_URL` нужен `host.docker.internal` и порт из `tripgoctl connect`.

```bash
make docker-build
export DATABASE_URL='postgres://tripgo:tripgo@host.docker.internal:21032/tripgo?sslmode=disable'
docker compose -f deploy/compose.yaml up
curl -sS -D- localhost:8080/ready
```

Порт `21032` замените на тот, что напечатал `tripgoctl connect`.
