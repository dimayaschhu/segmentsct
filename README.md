# segments: сервіс сегментів і компонентні тести на Godog

Прототип: gRPC-сервіс, який приймає події користувачів із NATS, зберігає дані в MongoDB і
перераховує сегменти. Компонентні тести викликають його лише через gRPC і події NATS, без моків.

## Що потрібно

- Go 1.26+
- Docker Desktop (запущений)
- `make`

## Швидкий старт

```bash
make up              # підняти NATS і MongoDB і дочекатися готовності
make test-component  # запустити компонентні тести
make down            # зупинити контейнери
```

Перший запуск довший: Docker завантажує образи, а Go завантажує модулі.

Сервіс для тестів окремо запускати не треба: тести піднімають його самі у своєму процесі
на вільному порту.

`make test-component` при успіху друкує лише `ok`. Щоб побачити сценарії крок за кроком:

```bash
go test ./test/component/... -count=1 -v
```

Один сценарій (пробіли в назві замінюються на `_`):

```bash
go test ./test/component/... -count=1 -v -run 'TestComponent/Results_are_sorted_by_user_id'
```

## Демо для команди

```bash
make up
make demo
```

Демо публікує подію `users.geo` і засинає на 60 секунд. Поки воно спить, в іншому терміналі:

```bash
docker compose exec mongo mongosh segments_ct --eval 'db.users.find({id: 101})'
```

Тести пишуть у базу `segments_ct`, а не в `segments`. Після сценарію колекції очищаються.

## Запуск сервісу вручну

```bash
make up
make run   # gRPC на :50051
```

В іншому терміналі (потрібен `grpcurl`: `brew install grpcurl`):

```bash
grpcurl -plaintext localhost:50051 list segments.v1.SegmentService

grpcurl -plaintext -d '{"id": 1, "name": "users in UA", "mongo_query": "{\"geo\": \"UA\"}"}' \
  localhost:50051 segments.v1.SegmentService/CreateSegment

grpcurl -plaintext localhost:50051 segments.v1.SegmentService/RunUpdateAllSegments

grpcurl -plaintext -d '{"id": 1}' localhost:50051 segments.v1.SegmentService/GetUsersInSegment
```

Користувачі з'являються лише з подій NATS (payload у protobuf), тому без них сегмент буде порожнім.
Повний ланцюжок «подія → перерахунок → результат» показують тести.

## Команди

| Команда | Що робить |
|---|---|
| `make up` / `make down` | підняти / зупинити NATS і MongoDB |
| `make run` | запустити сервіс |
| `make test-component` | компонентні тести (потрібен `make up`) |
| `make demo` | демо-сценарії з паузою |
| `make proto` | перегенерувати код із `proto/` (згенерований код уже в репозиторії) |

## Змінні оточення

| Змінна | За замовчуванням | Примітка |
|---|---|---|
| `GRPC_ADDR` | `:50051` | тести беруть вільний порт |
| `NATS_URL` | `nats://localhost:4222` | |
| `MONGO_URI` | `mongodb://localhost:27017` | |
| `MONGO_DB` | `segments` | для тестів `segments_ct`; задану тут базу тести очищають |
| `PAUSE_SCALE` | `1` | множник пауз у тестах: `PAUSE_SCALE=3 make test-component` |

## Структура

```
cmd/segments/               точка входу
internal/                   сервіс: app, consumer, recalc, store, config
proto/, gen/                контракти gRPC і подій, згенерований код
test/component/features/    сценарії
test/component/demo/        демо-сценарії
test/component/*_test.go    запуск сервісу і кроки Godog
```

Докладніше: `intent.md`, `spec.md`, `plan.md`.

## Якщо не працює

- `NATS/MongoDB is not reachable`: виконайте `make up`.
- `port is already allocated`: порт 4222 або 27017 зайнятий, зупиніть локальний NATS чи MongoDB.
- Тест інколи падає на перевірці результату після події: `PAUSE_SCALE=5 make test-component`.
