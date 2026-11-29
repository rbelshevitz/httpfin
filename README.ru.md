# httpfin: что на самом деле дошло до API

[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![Nginx](https://img.shields.io/badge/Nginx-1.28.3-009639?logo=nginx&logoColor=white)](Dockerfile)
[![Alpine](https://img.shields.io/badge/Alpine-3.23-0D597F?logo=alpinelinux&logoColor=white)](Dockerfile)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)](docker-compose.yml)
[![CI](https://github.com/rbelshevitz/httpfin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/rbelshevitz/httpfin/actions/workflows/ci.yml)

> **Тест говорит одно. API увидел другое. Посмотрим, что пришло на самом деле.**

`httpfin` — небольшой диагностический прибор на границе API. Поставьте его рядом
с входной точкой, отправьте один и тот же запрос разными клиентами и посмотрите,
что на самом деле дошло до границы API: кто пришёл, какой User-Agent указал клиент,
куда пошёл запрос, какой был статус, сколько он длился и какие HTTP/TLS-признаки
видны в этой точке.

Фраза «в браузере работает, а SDK падает» превращается в короткое сравнение, а
не в длинный спор. Сравнивайте браузеры, SDK, прокси, изменения ingress и
эталонный трафик `curl-impersonate` в одной точке наблюдения.

## Что видит httpfin

```mermaid
flowchart LR
    C[Клиент]
    N[Nginx / Go TLS]
    A[Приложение]
    H["HTTP-уровень<br/>метод · URL · статус · UA · IP · время · байты"]
    T["TLS на границе<br/>версия · SNI · ALPN"]

    C -->|TLS + HTTP| N
    N -->|HTTP| A
    N --> H
    N --> T

    classDef current fill:#eaf6ee,stroke:#2f7d4a,color:#123b21
    class H,T current
```

Показанные уровни уже доступны в текущем продукте.

Для большинства QA- и API-тестов достаточно текущих HTTP-наблюдений и полей TLS
на границе: запрос, клиент, User-Agent, профиль, статус, время, размер ответа,
версия TLS, SNI, ALPN и протокол.

## Зачем нужен httpfin?

Когда API отвечает не так, как ожидалось, одного тела ответа недостаточно.
`httpfin` показывает запрос в точке наблюдения: откуда он пришёл, по какому
маршруту прошёл, какой User-Agent передал клиент, какой профиль ему сопоставлен,
какие признаки TLS были видны и чем этот запрос отличается от предыдущего.

Так проще отделить ошибку API от изменения браузера, SDK, прокси, TLS или
настройки Nginx. Одно и то же наблюдение доступно в JSON, компактном интерфейсе и
отчёте, который можно приложить к расследованию QA, разработчика или DevOps.

## Что делает httpfin особенным?

`httpfin` не пытается заменить журналы доступа, метрики или WAF. Его отличительная
задача — воспроизводимое сравнение клиентов на границе ingress:

- прогнать один и тот же сценарий настоящими браузерами, SDK-подобными
  клиентами, `curl` или Postman через одну входную точку;
- сопоставить заявленный User-Agent с профилем клиента и HTTP/TLS-признаками,
  которые действительно дошли до этой точки;
- увидеть вместе статус, задержку, маршрут, размер ответа и изменения с
  предыдущим наблюдением, связав всё через request ID.

Так закрывается разрыв между «клиент говорит, что отправил это» и «граница API
реально получила вот это». Docker-полигон делает сравнение воспроизводимым, а
модуль Nginx позволяет использовать тот же подход рядом с настоящим ingress.
Профили и TLS-признаки — диагностические свидетельства, а не доказательство
личности клиента.

### Как определяется мобильный клиент

В наблюдении теперь отображаются класс устройства (`mobile`, `tablet` или
`desktop`), платформа, источник сигнала и уверенность. Классификатор сочетает
User-Agent с Client Hints: `Sec-CH-UA-Mobile`, `Sec-CH-UA-Platform` и, если
клиент их прислал после `Accept-CH`, `Sec-CH-UA-Model`/`Sec-CH-UA-Form-Factors`.
Для iOS основным сигналом обычно остаётся User-Agent, для Chromium на Android
доступны оба типа сигналов.

Это полезная диагностическая классификация, а не доказательство физического
устройства: браузер может подменить User-Agent, работать в режиме эмуляции или
не прислать Client Hints. Поэтому в интерфейсе рядом с бейджем показываются
источник и уверенность, а конфликтующие сигналы получают низкую уверенность.

## Нужен ли модуль Nginx?

Модуль нужен, когда Nginx принимает трафик на входе, завершает TLS и
проксирует запросы в приложение. Он передаёт Go-сборщику каждое завершённое
наблюдение: исходный адрес, который видит Nginx, URL, User-Agent, статус,
время, размер ответа, протокол, версию TLS, SNI и ALPN, если они доступны.

Модуль не нужен, если трафик принимает сам `httpfin`:

- `go-http` — прямое наблюдение HTTP на порту `8080`;
- `go-tls` — прямое HTTPS-наблюдение с полями TLS, SNI и ALPN;
- завершение TLS в Nginx — модуль Nginx и Go-сборщик вместе.

Первые два режима подходят для локального теста клиента или отдельного
диагностического слушателя. Режим с Nginx нужен, чтобы увидеть трафик, который
реально входит в существующую API-входную точку на Nginx.

## Пять шагов до первого наблюдения

Ниже — самый короткий путь к первому наблюдению в Docker-стенде. Устанавливать
Nginx на хост не нужно.

1. При необходимости создайте `.env` рядом с `docker-compose.yml` и задайте пароль:

   ```dotenv
   HTTPFIN_AUTH_USER=operator
   HTTPFIN_AUTH_PASSWORD=замените-на-длинный-случайный-пароль
   ```

   Если пароль задан, добавляйте к командам `curl` параметр
   `-u 'operator:замените-на-длинный-случайный-пароль'`.

2. Запустите стенд:

   ```bash
   docker compose up --build -d
   ```

3. Отправьте первый запрос через вход Nginx с TLS:

   ```bash
   curl -k --resolve inspector.example.test:8443:127.0.0.1 \
     --retry 10 --retry-connrefused \
     https://inspector.example.test:8443/app/api/catalog
   ```

4. Откройте страницу статуса: <https://inspector.example.test:8443/>.

5. Сохраните отчёт для разбора или задачи:

   ```bash
   curl -k --resolve inspector.example.test:8443:127.0.0.1 \
     https://inspector.example.test:8443/api/report > httpfin-report.txt
   ```

Для полного прогона браузеров и API-клиентов используйте раздел
«Диагностический полигон» ниже.

## Подробный запуск: рабочий режим

Направьте трафик приложения через Nginx с включённым модулем `httpfin`. Nginx
обслуживает трафик, а Go-сборщик получает наблюдения и отдаёт интерфейс и отчёты.

### Запуск с учётом переменных окружения

В первом терминале запустите сборщик на локальном адресе:

```bash
httpfin_addr=127.0.0.1:8080 \
httpfin_socket=/run/httpfin/events.sock \
go run ./cmd/httpfin
```

Если страница статуса или API доступны не только на локальном интерфейсе, включите Basic Auth.
Эндпоинт `/healthz` остаётся открытым для проверки состояния:

```bash
httpfin_auth_user=operator \
httpfin_auth_password='длинный-секрет' \
httpfin_addr=127.0.0.1:8080 \
go run ./cmd/httpfin
```

Используйте HTTPS или закрытую сеть для сборщика: Basic Auth не заменяет
шифрование транспорта.

Переменные окружения удобны для Docker Compose, systemd и секретов. Доступные
переменные:

| Переменная | Значение по умолчанию |
|---|---|
| `httpfin_addr` | `127.0.0.1:8080` |
| `httpfin_tls_addr` | `:8443` |
| `httpfin_tls_cert` | HTTPS выключен |
| `httpfin_tls_key` | HTTPS выключен |
| `httpfin_socket` | не создаётся; нужен для Nginx-модуля |
| `httpfin_auth_user` | без аутентификации |
| `httpfin_auth_password` | без аутентификации |
| `httpfin_demo` | выключено; значение `1` включает |
| `httpfin_test_endpoint` | выключено; значение `1` включает |

Пароль лучше передавать через переменную окружения, файл окружения systemd или
секрет Docker, а не через `-auth-password`: параметры процесса могут быть видны
в списке процессов и журналах запуска.

Имена переменных — `httpfin_auth_user` и `httpfin_auth_password`. Для Docker
Compose создайте рядом с `docker-compose.yml` локальный файл `.env` и не
добавляйте его в git:

```dotenv
HTTPFIN_AUTH_USER=operator
HTTPFIN_AUTH_PASSWORD=замените-на-длинный-случайный-пароль
```

После этого запустите контейнер обычной командой:

```bash
docker compose up -d --build
```

### Запуск с параметрами командной строки

Параметры командной строки удобны для разового запуска и systemd-юнита.
Если один и тот же параметр задан несколькими способами, действует приоритет:
параметр командной строки, переменная окружения, значение по умолчанию.

```bash
./httpfin \
  -addr 127.0.0.1:8080 \
  -socket /run/httpfin/events.sock \
  -auth-user operator \
  -auth-password 'длинный-секрет'
```

Посмотреть все параметры:

```bash
./httpfin -h
```

#### Доступные параметры

| Параметр | По умолчанию |
|---|---|
| `-addr` | `127.0.0.1:8080` |
| `-tls-addr` | `:8443` |
| `-tls-cert` | HTTPS выключен |
| `-tls-key` | HTTPS выключен |
| `-socket` | не создаётся; нужен для Nginx-модуля |
| `-auth-user` | без аутентификации |
| `-auth-password` | без аутентификации |
| `-demo` | выключено |
| `-test-endpoint` | выключено |

Проверка API:

```bash
curl -k -i https://inspector.example.test:8443/api/connections
curl -k -u 'operator:замените-на-длинный-случайный-пароль' \
  https://inspector.example.test:8443/api/connections
curl -k -i https://inspector.example.test:8443/healthz
```

Ожидаемые коды — `401`, `200` и `204` соответственно. При установке с
systemd задайте те же две переменные в `/etc/httpfin/httpfin.env` и
перезапустите сервис `httpfin`.

Чтобы отделить один эксперимент от обычного трафика, добавьте к запросам
диагностический заголовок:

```bash
curl -k -H 'X-Httpfin-Session: incident-17' \
  https://inspector.example.test:8443/api/catalog
```

Идентификатор сессии попадёт в наблюдение, а различие с предыдущим запросом будет
строиться только внутри той же сессии. Это метка для корреляции, а не секрет.

Перед этим создайте `/run/httpfin` и дайте пользователю Nginx доступ к сокету.
Готовые файлы службы systemd и окружения находятся в `deploy/systemd/`; подробности
прав доступа приведены в документации по режимам работы.

В Nginx задайте тот же Unix-сокет и включите модуль в блоке `server` или
`location`, который проксирует запросы в ваше приложение:

```nginx
httpfin_socket /run/httpfin/events.sock;

server {
    listen 443 ssl;
    server_name api.example.test;

    ssl_certificate     /etc/nginx/tls/api.example.test.fullchain.pem;
    ssl_certificate_key /etc/nginx/tls/api.example.test.key;

    httpfin on;
    location / {
        proxy_pass http://your_application;
    }
}
```

Для локальной проверки создайте самоподписанный сертификат и направьте
примерное имя хоста на localhost:

```bash
sudo install -d -m 0750 /etc/nginx/tls
sudo openssl req -x509 -nodes -newkey rsa:2048 -days 7 \
  -keyout /etc/nginx/tls/api.example.test.key \
  -out /etc/nginx/tls/api.example.test.fullchain.pem \
  -subj '/CN=api.example.test' \
  -addext 'subjectAltName=DNS:api.example.test'
echo '127.0.0.1 api.example.test' | sudo tee -a /etc/hosts
sudo nginx -t && sudo systemctl reload nginx
curl -kfsS https://api.example.test/health
```

Опция `-k` нужна только для этого локального самоподписанного сертификата. Для
реального имени используйте доверенный сертификат, например через Certbot:

```bash
sudo certbot --nginx -d api.example.com
```

Обычно Certbot создаёт файлы в
`/etc/letsencrypt/live/api.example.com/`; укажите эти пути в
`ssl_certificate` и `ssl_certificate_key` либо смонтируйте сертификаты в пути
из примера. Самоподписанный сертификат нельзя использовать в рабочей среде.

Полная установка модуля, права на сокет и TLS-конфигурация описаны в
[`docs/OPERATING_MODES.ru.md`](docs/OPERATING_MODES.ru.md).

### Тестовый API и проверочные сценарии

В Docker-образ уже входит детерминированный тестовый API за маршрутом `/app/`.
Он удобен для демонстраций и проверки ingress: задержка, статус и размер
ответа задаются явно, без случайных сбоев:

```bash
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/catalog'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/slow?delay_ms=250'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/error?status=503'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/rate-limit'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  -H 'X-Request-ID: demo-17' \
  'https://inspector.example.test:8443/app/api/echo'
```

Доступны сценарии `catalog`, `orders`, `slow`, `error`, `rate-limit`, `large`,
`redirect` и `echo`. Задержка ограничена 5 секундами, тело — 1 MiB, а `echo`
намеренно не возвращает секреты вроде `Authorization` и `Cookie`. Эти же
сценарии проверяются в `tests/container-smoke.sh`.

Теперь отправьте запрос именно через входную точку приложения:

```bash
curl -fsS https://api.example.test/health \
  -H 'User-Agent: QA-client/1.0'
```

Проверьте, что запрос попал в сборщик, и откройте страницу статуса:

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/api/ingest
curl -fsS http://127.0.0.1:8080/api/connections
curl -fsS http://127.0.0.1:8080/api/connections/<request-id>
curl -fsS http://127.0.0.1:8080/api/report > httpfin-report.txt
curl -fsS http://127.0.0.1:8080/report > httpfin-report.html
```

В браузере откройте веб-интерфейс страницы статуса на порту `8080`:
<http://127.0.0.1:8080/>. HTML-отчёт — по адресу
<http://127.0.0.1:8080/report>, сводка — через
`/api/snapshot`, а события в реальном времени — через `/events` (SSE). На странице статуса
отображаются последние наблюдения, источник определения, транспортные признаки
и подробности выбранной записи.

В режиме реального времени раскрытие строки подгружает полное наблюдение через
`GET /api/connections/{request-id}`; статический HTML-отчёт остаётся
самодостаточным.

`GET /api/ingest` показывает счётчики конвейера приёма. `received` — прочитанные
события, `decoded` — корректный JSON, `stored` — события, переданные в
хранилище, `dropped` — отброшенные из-за ошибки JSON или проверки события.
Это показатели доставки телеметрии, а не риска или качества клиентских
запросов.

Для ingress-nginx отправляйте JSON-записи его `log-format-upstream` в ту же
точку API. Один POST может содержать один JSON-объект или несколько JSON-строк:

```bash
printf '%s\n' '{"time":"2026-11-29T12:04:05Z","remote_addr":"203.0.113.8","request_id":"req-17","method":"GET","path":"/v1/orders","host":"api.example.com","status":200,"request_time":0.042,"upstream_response_time":0.038,"upstream_status":200,"upstream_addr":"10.42.1.17:8080","namespace":"payments","ingress_name":"api-ingress","service_name":"orders-api","user_agent":"curl/8.7.1"}' | curl -fsS http://127.0.0.1:8080/api/ingest --data-binary @-
```

Нормализованная запись сохраняет вместе клиента, маршрут ingress,
Kubernetes Service, upstream и request ID. Точка API принимает телеметрию из
журнала доступа и не обращается к Kubernetes API.

По умолчанию сервис слушает только `127.0.0.1:8080` и хранит ограниченное
число последних наблюдений в памяти. Другой адрес и порт задаются переменной
`httpfin_addr`, например `httpfin_addr=127.0.0.1:18080`. Демонстрационные
записи включаются только через `httpfin_demo=1`.

### Прямой локальный режим

Если нужно проверить только HTTP/TLS-поля без Nginx и реального приложения,
`httpfin` можно запустить как самостоятельный слушатель Go. Это режим локальной
диагностики, а не проксирование трафика рабочей среды:

```bash
go run ./cmd/httpfin
curl -v http://127.0.0.1:8080/healthz
```

## Основной режим

```text
клиент -- TLS --> Nginx -- HTTP --> API
                    │
                    └─ модуль httpfin → Go-сборщик → отчёт/API
```

В рекомендуемом режиме Nginx завершает TLS. Модуль получает HTTP-данные,
версию TLS, SNI и ALPN, а затем отправляет ограниченное
неблокирующее событие в Go через Unix-датаграмму. Если сборщик недоступен, Nginx
продолжает обслуживать запросы, но событие может потеряться.

Отчёт создаётся при запросе к `/api/report` и не записывается сервисом в файл.
Сохранить его можно перенаправлением вывода, как в примере выше.

## Что показывает текущий httpfin

- метод HTTP, путь, статус и исходный IP-адрес;
- User-Agent и эвристический профиль клиента;
- TLS-версию, SNI и ALPN, если они доступны в точке наблюдения;
- изменения признаков между последовательными наблюдениями;
- JSON API, интерфейс и текстовый отчёт.

В прямом Go-режиме время обработки и размер ответа попадают в запись. Модуль
Nginx также передаёт время запроса, размер ответа и протокол, если эти
переменные доступны.

## Важные ограничения

Набор полей зависит от точки наблюдения. Пустое поле означает «в этой точке не
наблюдалось», а не ошибку клиента.

### Nginx HTTP-модуль

После завершения TLS модуль видит данные запроса из Nginx: метод, URI,
User-Agent, исходный адрес, итоговый HTTP-статус, согласованную версию TLS,
SNI и ALPN. Он также передаёт время запроса, размер ответа и протокол.
Событие отправляется в Go после обработки запроса через неблокирующую
Unix-датаграмму.

Заголовки ответа пока не входят в схему события.

Время и размер ответа нормализуются в `elapsed_ms` и `bytes`, если переменные
Nginx доступны. Если значение не удалось получить, поле остаётся равным нулю.

### Прямой Go TLS

Если `httpfin` сам завершает HTTPS, он дополнительно получает согласованную
версию TLS, SNI и выбранный ALPN, а также список предложенных клиентом ALPN.
В этом режиме httpfin также измеряет время и размер ответа.

### TLS passthrough

При TLS passthrough Nginx не завершает TLS, а только пересылает зашифрованный
поток. HTTP-модуль httpfin в такой цепочке не видит URL, заголовки,
User-Agent и статус ответа. `ssl_preread` может дать самому Nginx SNI,
предложенный ALPN и заявленную версию TLS для маршрутизации, но текущая версия
httpfin не принимает эти поля потокового режима как полноценное наблюдение.

User-Agent и определённый по нему профиль являются заявленными или
эвристическими признаками и могут быть подделаны. TLS-поля показывают то, что
дошло до выбранной точки завершения TLS; они не доказывают личность клиента.
Отчёт предназначен для диагностики, а не для аутентификации или блокировки.

## Docker

Docker-образ — демонстрационный образ для проверок. Он содержит Nginx, сам httpfin
и небольшое тестовое API. Это не сервер приложения для рабочей среды и не подключение
к вашему бизнес-приложению.

Nginx принимает HTTPS на `8443`, отправляет событие в Go через Unix-сокет и
проксирует запросы `/app/` во встроенный тестовый API на `127.0.0.1:9000`. Сама
страница статуса и API httpfin доступны через остальные маршруты.

### Диагностический полигон

В Docker включён небольшой воспроизводимый полигон для проверки ingress. С одной
стороны находятся разные типы клиентов, с другой — детерминированный тестовый API
за одной и той же границей TLS в Nginx. Маршруты, ответы и `X-Request-ID`
фиксированы, поэтому меняются именно клиентские признаки: профиль, User-Agent,
версия HTTP и видимые сигналы TLS.

Главный снимок — полная матрица клиентов: одинаковые сценарии с успешным
ответом, задержкой, `503` и `429` для CLI, Postman, настольных браузеров и
мобильной эмуляции Android/iPhone/iPad. В одном кадре видны покрытие полигона,
режим клиента и итог каждой проверки.

![Полная матрица httpfin: 45/45 сценариев через один ingress](artifacts/httpfin-wow-matrix.png)

Результаты запуска также доступны в виде [HTML-матрицы](artifacts/httpfin-client-matrix.html).
Дополнительный снимок показывает тот же трафик внутри httpfin: профили, статусы,
время и детали TLS/HTTP.

![Страница статуса httpfin на ingress](artifacts/httpfin-wow-status.png)

### Лаборатория клиентов: матрица браузеров и API-клиентов

Для воспроизводимой демонстрации с настоящим клиентским трафиком включите
необязательный Compose-профиль:

```bash
docker compose --profile client-lab up --build \
  --abort-on-container-exit --exit-code-from client-lab
```

Стенд использует встроенный `httpfin-mock-api` за TLS-входом Nginx. Лаборатория
клиентов прогоняет одинаковые сценарии через `/app/` в Firefox, Chromium,
Google Chrome и Microsoft Edge, в эмуляции Android Pixel, iPhone и iPad через
Playwright WebKit, а также с помощью `curl` по HTTP/2 и Newman с коллекцией
Postman.
Результаты сохраняются в HTML-матрицу и PNG-снимки:
`artifacts/httpfin-client-matrix.html`, `artifacts/httpfin-wow-matrix.png` и
`artifacts/httpfin-wow-status.png`.

Мобильные сценарии используют эмуляцию браузерного контекста: это позволяет
воспроизводимо проверить User-Agent, touch/mobile-признаки, Client Hints и
размер viewport. Это не полноценная замена физическому Android или iPhone и
не утверждает, что запрос пришёл именно с конкретной модели.

Маршруты тестового API детерминированы: `catalog` и `echo` возвращают 200,
`slow?delay_ms=180` добавляет задержку, `error?status=503` возвращает 503,
`rate-limit` возвращает 429. Каждый клиент получает свой `X-Request-ID`, поэтому
его можно проследить от матрицы клиентов до наблюдения httpfin.

Так проверяются завершение TLS, модуль Nginx, доставка события, запрос к
приложению и отчёт. Для проверки сразу после запуска выполните:

```bash
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/app/api/catalog
curl -k --resolve inspector.example.test:8443:127.0.0.1 -X POST \
  https://inspector.example.test:8443/app/login
```

Чтобы наблюдать настоящее приложение, замените `proxy_pass` в Nginx-конфигурации
на адрес API и оставьте отдельный маршрут к сборщику для страницы статуса и
отчётов.

```bash
docker compose up --build
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/healthz
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/api/report > httpfin-report.txt
```

Без Compose-плагина:

```bash
docker build --pull=false -t httpfin:local .
docker run -d --rm --name httpfin -p 8443:8443 httpfin:local
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/healthz
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/api/report > httpfin-report.txt
docker rm -f httpfin
```

Образ создаёт временный самоподписанный сертификат только для проверки. В рабочей
среде сертификат и ключ нужно передавать Nginx как секреты только для чтения.
Если Alpine не может скачать пакеты из-за DNS, повторите сборку с
`--network=host`.

## Документация

- [`docs/USE_CASES.ru.md`](docs/USE_CASES.ru.md) — практические сценарии для API, QA и эксплуатации;
- [`docs/OPERATING_MODES.ru.md`](docs/OPERATING_MODES.ru.md) — TLS, сертификаты и режимы Nginx;
- [`docs/INTEGRATION_FORMAT.ru.md`](docs/INTEGRATION_FORMAT.ru.md) — событие модуля и формат отчёта;
- [`docs/DEVOPS_RUNBOOK.ru.md`](docs/DEVOPS_RUNBOOK.ru.md) — эксплуатационная диагностика;
- [`docs/OBSERVATION_SEMANTICS.ru.md`](docs/OBSERVATION_SEMANTICS.ru.md) — семантика наблюдаемых HTTP- и транспортных признаков;
- [`docs/SECURITY_AUDIT.ru.md`](docs/SECURITY_AUDIT.ru.md) — аудит безопасности и надёжности;
- [`TODO.ru.md`](TODO.ru.md) — текущий план работ.

## Проверки разработки

```bash
go test ./...
go vet ./...
./tests/nginx-module-static.sh
./tests/container-smoke.sh
```

Полную сборку Docker/Nginx-модуля можно вручную запустить в GitHub Actions
через workflow `Manual Docker build`. Быстрый CI проверяет Go-код и исходник модуля.

English documentation: [`README.md`](README.md).
