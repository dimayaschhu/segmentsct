# Spec: сервіс сегментів користувачів

Крок Design із плейбука: вимоги й дизайн в одному файлі. Підписується до початку Build.
Витікає з `intent.md`. Ключова ідея: сценарії перевіряють тільки видиму ззовні поведінку
(gRPC і події NATS), тому переживають будь-який рефакторинг.

## Модель даних (MongoDB)
| Колекція | Поля |
|---|---|
| `segments` | `id` int64, `name` string, `mongoQuery` string |
| `users` | `id` int64, `geo` string, `isTest` bool |
| `results` | `segmentID` int64, `userIDs` []int64 |

`mongoQuery` це готовий фільтр для колекції `users` у форматі Extended JSON,
наприклад `{"geo": "UA", "isTest": false}`.

## gRPC (`proto/segments/v1/segments.proto`)
- `CreateSegment({id, name, mongo_query})`
- `GetUsersInSegment({id})` повертає `user_ids`
- `RunUpdateAllSegments({})` перераховує всі сегменти й повертає `updated`, кількість оновлених

## Події NATS (`proto/segments/v1/events.proto`, payload це protobuf)
- subject `users.test_user`: `TestUserEvent {user_id, is_test}`
- subject `users.geo`: `GeoUserEvent {user_id, geo}`

## Вимоги
- R1 `CreateSegment` зберігає сегмент у `segments`.
- R2 `CreateSegment` з уже існуючим `id` повертає `ALREADY_EXISTS` і не змінює збережений сегмент.
- R3 `INVALID_ARGUMENT`, якщо будь-яке з полів не заповнене: `id` = 0, `name` або `mongo_query` порожні.
  Нічого не зберігається. Вміст `mongo_query` при створенні не перевіряється (рішення: валідація
  тільки на заповненість полів).
- R4 `GetUsersInSegment` повертає `user_ids` із `results` за останнім перерахунком, відсортовані за зростанням.
  Для невідомого сегмента це `NOT_FOUND`. Для сегмента, який ще не перераховували, це порожній список.
- R5 `RunUpdateAllSegments` для кожного сегмента виконує його `mongoQuery` по `users` і записує
  `userIDs` у `results` (повна заміна попереднього результату). Метод синхронний: коли він повернувся,
  результати вже записані. Відповідь містить лише кількість оновлених сегментів (`updated`).
- R6 `RunUpdateAllSegments` не залежить від порядку сегментів, а повторний запуск без змін у даних
  дає той самий результат. Сегмент, чий `mongoQuery` не вдалося виконати (наприклад, він не є
  коректним JSON), пропускається, не зупиняє інші сегменти і не рахується в `updated`.
- R7 Подія `TestUserEvent` створює або оновлює користувача: виставляє `isTest`, а `geo` не чіпає.
- R8 Подія `GeoUserEvent` створює або оновлює користувача: виставляє `geo`, а `isTest` не чіпає.
- R9 Нового користувача, створеного подією, вважаємо `isTest=false` і `geo=""`, поки не прийде відповідна подія.
- R10 Повторна доставка тієї самої події не змінює результат (ідемпотентність). Остання подія виграє.
- R11 Некоректна подія (не розбирається як protobuf, `user_id` ≤ 0) ігнорується, консюмер працює далі.
- R12 Події самі по собі не змінюють `results`: результат оновлює тільки перерахунок сегментів.
- R13 Продуктивність (не перевіряється компонентними тестами): повний перерахунок 10 000 сегментів
  має вкладатися в 1 хвилину.
- R14 Одночасно виконується не більше одного перерахунку. Якщо перерахунок уже йде (інший виклик
  `RunUpdateAllSegments`), наступний виклик чекає його завершення, а потім виконується повністю.
  Виклик `RunUpdateAllSegments` повертається, коли завершився саме його перерахунок.

## Дизайн
```
client --gRPC--> Service --> MongoDB: segments, results
publisher --NATS users.*--> Consumer (в сервісі) --> MongoDB: users
RunUpdateAllSegments: segments --mongoQuery--> users --> results
```
- Користувача оновлюємо upsert-ом за `id`, окремо по кожному полю, тож `testUser` і `geoUsers` не затирають одне одного.
- `CreateSegment` покладається на унікальний індекс MongoDB по полю `id` (створюється при старті сервісу), а не на «спершу прочитай». Такі самі унікальні індекси є на `users.id` і `results.segmentID`.
- `mongoQuery` розбирається через `bson.UnmarshalExtJSON` під час перерахунку (не при створенні)
  і виконується як `Find` по `users`. Це фільтр, а не aggregation pipeline.
- NATS core, без JetStream: простіше для прототипу, гарантій доставки немає.
- Перерахунок це одна функція, яку викликає gRPC-метод `RunUpdateAllSegments`. Планувальника (cron) у
  прототипі немає: перерахунок запускає лише цей виклик, тож момент перерахунку визначає тест.
  (У робочому проєкті той самий перерахунок запускає cron раз на хвилину.)
- Взаємне виключення перерахунків (R14): один м'ютекс навколо функції перерахунку в межах процесу.
  Для прототипу це один екземпляр сервісу. Якщо сервіс масштабуватимуть на кілька екземплярів,
  знадобиться розподілений замок (наприклад, у MongoDB).

## Як тестуємо (Godog)
- Реальні NATS і MongoDB із `docker-compose`. Моків немає.
- Тест працює тільки через gRPC-клієнт і публікує події в NATS як звичайний видавець.
  Користувачів видно лише крізь сегменти: подія, потім `RunUpdateAllSegments`, потім `GetUsersInSegment`.
- Події асинхронні, тому після публікації події сценарій робить паузу в мілісекундах і лише потім
  викликає `RunUpdateAllSegments`. Окремих кроків з повторами й таймаутами немає: тільки пауза.
- Усі значення (`id`, `geo`, повідомлення подій) записані прямо в `.feature`, без плейсхолдерів: сценарій
  читається так, як виконується. Ізоляцію забезпечує тестовий код, а не сценарій: після кожного сценарію
  хук `After` очищає (truncate) колекції `segments`, `users`, `results`, а один раз на початку запуску
  їх очищає `BeforeSuite`, на випадок залишків від перерваного запуску. Тому кожен сценарій починає з порожньої бази, може
  користуватися тими самими `id` і `geo`, а `RunUpdateAllSegments` повертає точну кількість `updated`.
  Сценарії виконуються послідовно (паралельний запуск на одній базі не підтримуємо).

## Кроки Godog: універсальні, без окремого коду на кожен метод і подію
Файли `.feature` пишемо англійською: і ключові слова Gherkin (`Feature`, `Scenario`, `Given`, `When`,
`Then`, `And`), і тексти кроків. Кроків усього шість (виклик, відповідь, помилка, подія, пауза, сон для демо).
Запит і відповідь, і повідомлення подій описуються в тестах як JSON за proto-схемою
(protojson), тому нові метод чи подія не потребують нового Go-коду в тестах.

1. Виклик gRPC-методу:
   ```gherkin
   When I call method "CreateSegment" with request
     """
     {"id": 1, "name": "ua", "mongo_query": {"geo": "UA"}}
     """
   Then I receive response
     """
     {}
     """
   ```
   Помилка перевіряється окремим кроком: `Then I receive error "ALREADY_EXISTS"`.
2. Публікація події:
   ```gherkin
   When I publish an event to "users.geo" with message
     """
     {"user_id": 101, "geo": "UA"}
     """
   ```
3. Пауза в мілісекундах: `When I wait 300 milliseconds`. Систему проєктують так, щоб перерахунок
   10 000 сегментів вкладався в хвилину (R13), тому на кількох сегментах тесту вистачає
   мілісекундної паузи. Це найпростіший спосіб дочекатися обробки події і єдиний спосіб
   перевірити, що щось не сталося («після паузи результат не змінився»).
   Пауза масштабується змінною оточення `PAUSE_SCALE` (за замовчуванням 1, у повільному CI можна 3),
   тож не доводиться правити сценарії.
4. Сон для демонстрації: `When I sleep for 60 seconds`. На відміну від паузи, це секунди, і вони не
   масштабуються `PAUSE_SCALE`. Крок призначений для людини: сценарій зупиняється, а ви відкриваєте
   MongoDB (`mongosh` або Compass) і показуєте команді, що подія справді збережена. Хук `After`
   очищає колекції лише після сценарію, тож під час сну дані ще в базі. Крок пише в консоль, що саме
   можна подивитись. Такі сценарії лежать в окремій директорії `test/component/demo/` (з тегом `@demo` для наочності),
   тож звичайний `make test-component` і CI їх не запускають, а демо запускається окремо (`make demo`).

Як це працює:
- gRPC-метод знаходиться за імʼям у descriptor-і зі згенерованого коду (`protoreflect`, `dynamicpb`), тож код
  на кожен метод не потрібен.
- Subject події відповідає типу повідомлення через один рядок у реєстрі в тестовому коді
  (`users.geo` → `GeoUserEvent`). Нова подія це один рядок.
- Відповідь порівнюється як підмножина: в очікуваному JSON перелічені тільки поля, які важливі для
  сценарію. Виняток це масиви: вони порівнюються точно (вони відсортовані, R4), а `[]` означає «порожньо
  або поле відсутнє». Це важливо, бо protojson не виводить порожній масив, і `{}` як очікування
  пройшов би навіть тоді, коли користувачі в сегменті є. Щоб перевірити, що список порожній,
  пишемо `{"user_ids": []}`.
- Поле типу `string`, у якому лежить JSON (`mongo_query`), можна писати в тесті як JSON-обʼєкт,
  а тестовий код сам серіалізує його в рядок. Так не треба екранувати лапки.
- Значення беруться тільки з `.feature`: код кроків нічого не підставляє й не генерує. Чисту базу
  для кожного сценарію забезпечує хук `After` (очищає `segments`, `users`, `results`) і `BeforeSuite` (те саме на старті запуску).
- Один крок із docstring-ом не може мати два JSON одночасно, тому виклик і очікувана відповідь
  це два послідовні кроки.

Що ми цим втрачаємо і чим це компенсуємо: сценарії говорять мовою API, а не бізнесу. Якщо команді
буде незручно, поверх цих кроків можна додати кілька бізнес-кроків (наприклад,
`Given a user in geo "UA"`), які всередині викликають універсальні. Це робиться пізніше й не
ламає наявні сценарії.

## Приклад повного успішного сценарію
Файл `test/component/features/segments.feature`. Тут використані всі кроки.

```gherkin
Feature: User segments

  Scenario: Creating a segment without a name is rejected
    When I call method "CreateSegment" with request
      """
      {"id": 1, "mongo_query": {"geo": "UA", "isTest": false}}
      """
    Then I receive error "INVALID_ARGUMENT"

  Scenario: A new segment has no users until it is calculated
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA", "isTest": false}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": []}
      """

  Scenario Outline: Only non-test users with the segment's geo get into the segment
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA", "isTest": false}}
      """
    Then I receive response
      """
      {}
      """

    # The user gets a geo and a test flag
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "<geo>"}
      """
    And I publish an event to "users.test_user" with message
      """
      {"user_id": 101, "is_test": <is_test>}
      """

    # Events are processed asynchronously, so give the consumer a moment
    And I wait 300 milliseconds
    When I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": <user_ids>}
      """

    Examples:
      | case                              | geo | is_test | user_ids |
      | regular user from the segment geo | UA  | false   | [101]    |
      | test user from the segment geo    | UA  | true    | []       |
      | regular user from another geo     | PL  | false   | []       |
      | test user from another geo        | PL  | true    | []       |

  Scenario: Creating a segment with an existing id is rejected
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "first", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "second", "mongo_query": {"geo": "UA"}}
      """
    Then I receive error "ALREADY_EXISTS"

  # Demo scenario: lives in test/component/demo/demo.feature, not in segments.feature
  @demo
  Scenario: Demo: a published event is saved to the database
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 300 milliseconds
    # Open MongoDB now and run: db.users.find({id: 101})
    # Expected document: {id: 101, geo: "UA", isTest: false}
    And I sleep for 60 seconds
```

Примітки до прикладу:
- Значення `id` і `geo` у файлі задані явно: сегмент `1`, користувач `101`, `geo` це `UA` або `PL`.
- Третій сценарій це `Scenario Outline`: тіло написане один раз, а таблиця `Examples` перелічує випадки
  (хто має потрапити в сегмент, а хто ні). Godog підставляє `<geo>`, `<is_test>` і `<user_ids>` з рядка
  таблиці в кроки та в docstring-и, і кожен рядок виконується як окремий сценарій з чистою базою.
  Колонка `case` кроками не використовується, це просто підпис рядка. Новий випадок це один новий рядок.
- Кожен сценарій починається з порожньої бази (її очищено після попереднього), тому після `RunUpdateAllSegments` ми очікуємо точне `{"updated": 1}`.
- Пауза 300 мс потрібна, бо події обробляються асинхронно. Так само паузою перевіряємо, що щось не
  сталося (R12): подія не змінює `results` до наступного перерахунку.
- Ціна простоти: фіксована пауза. Якщо сервіс інколи не встигає, збільшуємо `PAUSE_SCALE`, а не міняємо
  сценарії.
- Вичерпний перелік кроків: `I call method … with request`, `I receive response`, `I receive error`,
  `I publish an event to … with message`, `I wait N milliseconds`, `I sleep for N seconds`.
- Останній сценарій (з тегом `@demo`) не перевіряє поведінку, а показує людям вміст бази. Тому він
  лежить в окремій директорії `test/component/demo/`, поза звичайним запуском і CI, і запускається окремо (`make demo`). Щоб побачити дані,
  порт MongoDB має бути відкритий на вашу машину в `docker-compose`.

## Сценарії (чернетка для `.feature`)
- Створений сегмент без користувачів повертає порожній список після перерахунку.
- Користувач із подією `geo` потрапляє в сегмент за цим `geo`.
- Тестового користувача можна виключити з сегмента фільтром `isTest=false`.
- Подія `testUser` не затирає `geo`, а подія `geo` не затирає `isTest`.
- Користувач, у якого змінили `geo`, виходить зі старого сегмента й потрапляє в новий після перерахунку.
- До перерахунку результат сегмента не змінюється, незважаючи на нові події.
- Повторний `CreateSegment` з тим самим `id` відхиляється й не змінює сегмент.
- `CreateSegment` з порожнім полем відхиляється.
- Сегмент зі зламаним `mongoQuery` пропускається під час перерахунку й не заважає іншим.
- `GetUsersInSegment` для невідомого сегмента повертає `NotFound`.
- Зламана подія ігнорується, а наступна коректна обробляється.
- Повторна подія не дублює користувача в результаті.

## Прийняті рішення
- Валідація `CreateSegment` тільки на заповненість полів. Небезпечні оператори в `mongoQuery`
  (наприклад `$where`) для прототипу не обробляємо.
- `RunUpdateAllSegments` повертає тільки кількість оновлених сегментів.
- `GetUsersInSegment` завжди читає з `results`.
- Поля документа `users` в MongoDB: `id`, `geo`, `isTest`.
- Файли `.feature` пишемо англійською (ключові слова Gherkin і тексти кроків).
- Чекаємо тільки кроком-паузою (`I wait N milliseconds`), без кроку «протягом N секунд» з повторами.
- Кілька схожих випадків описуємо як `Scenario Outline` з таблицею `Examples`, а не копіюємо сценарій.
- Один перерахунок за раз: якщо він уже йде, наступний виклик `RunUpdateAllSegments`
  чекає завершення (R14). У прототипі це м'ютекс у межах одного процесу.
- Для демонстрації є крок `I sleep for N seconds` (секунди, без `PAUSE_SCALE`). Сценарії з ним лежать
  в окремій директорії `test/component/demo/` і не входять у звичайний запуск та CI.
- Планувальника (cron) у прототипі немає: перерахунок запускає тільки `RunUpdateAllSegments`.
- Усі значення беремо прямо з `.feature`, без плейсхолдерів `{{...}}`. Ізоляція: хук `After`
  очищає колекції `segments`, `users`, `results` після кожного сценарію, а `BeforeSuite` робить те саме
  один раз на старті; сценарії йдуть послідовно.

## Відкриті питання
Немає.

## Відхилені альтернативи
- Мокати NATS або MongoDB у тестах: приховують помилки серіалізації, підписки та запитів.
- Читати чи писати колекції напряму зі сценаріїв: прив'язує тести до схеми зберігання, і рефакторинг їх зламає.
  Єдиний виняток це хуки `After` і `BeforeSuite`, які лише очищають колекції і не належать до сценаріїв.
- Плейсхолдери з унікальними значеннями (`{{id:...}}`, `{{geo}}`) замість очищення бази: сценарії менш
  читабельні, а значення неявні.
- Крок «within N seconds the following sequence succeeds» (повтор «перерахувати й прочитати» до таймауту):
  надійніше за фіксовану паузу, але складніший крок і сценарії. Повернемось, якщо пауза даватиме нестабільність.
- JetStream: надійніша доставка, але більше налаштувань; повернемось після демо.
- ClickHouse: для прототипу зайвий.

## Підпис
- [ ] Dima (автор)
- [ ] Другий рев'юер
