# Distributed Transactions — Saga (Orchestrator)

Проект демонстрирует реализацию распределённой транзакции через паттерн **Saga (оркестратор)**.


## Структура проекта
```
├── order/       # Оркестратор (Saga)
├── payment/     # Микросервис оплаты - авторизация платежа (есть компенсация `cancel`)
├── warehouse/   # Микросервис склада - резерв товара (компенсация `release`)
├── delivery/    # Микросервис доставки - бронирование слота (компенсация `cancel`)
├── k8s/         # Манифесты (или Helm chart)
└── OrderSaga.postman_collection.json
```

## 0) Выбранный паттерн
Используется **Saga (Orchestrator)**: `order` вызывает локальные транзакции в `payment`, `warehouse`, `delivery`. 
Паттерн: Saga (оркестратор).
2PC в микросервисах даёт сильную согласованность, но противоречит целям MSA: требует очень надёжной сети/инфры, не поддерживается большинством брокеров/NoSQL «из коробки», часто становится антипаттерном для микросервисов. Саги, напротив, позволяют держать согласованность в конечном счёте за счёт локальных транзакций и компенсирующих действий. В качестве техники изоляции используем semantic lock (состояние заказа *_PENDING) и compensation для откатов.

# Почему не 2PC:
высокая связность и требования к доступности/надёжности, неудобно в MSA.

# Почему Saga Orchestrator: 
проще управлять потоком и ошибками в одном месте; явные компенсирующие шаги; хорошая наблюдаемость.
При ошибке любого шага выполняются компенсирующие действия в обратном порядке.
Все вызовы идемпотентны по заголовку `X-Idempotency-Key`.

## 1) Установка в Kubernetes

**Namespace**: `msa-homework`

### Вариант A: из манифестов
```bash
kubectl create namespace msa-homework
kubectl -n msa-homework apply -f k8s/
```
Ingress ожидает домен **arch.homework** (нужно добавить IP ingress-контроллера в /etc/hosts).

### Вариант B: Helm
```bash
kubectl create namespace msa-homework
helm upgrade --install order-saga-demo ./helm/order-saga-demo   --namespace msa-homework   --set global.baseHost=arch.homework
```

## 2) Локальный запуск (docker-compose)
```bash
docker compose build
docker compose up -d
curl -s http://localhost:8080/order/health
```

## 3) Контракты API
- `POST /order/create` — создаёт заказ (ответ 201: `{order_id, state:PENDING}`), статус см. `GET /order/{id}`
- `POST /payment/authorize`, `POST /payment/cancel`
- `POST /warehouse/reserve`, `POST /warehouse/release`
- `POST /delivery/schedule`, `POST /delivery/cancel`
- Health: `/order/health`, `/payment/health`, `/warehouse/health`, `/delivery/health`

Для тестирования отказов используйте заголовок: `X-Fail-Stage: payment|warehouse|delivery`.

## 4) Postman
Импортируем `postman/OrderSaga.postman_collection.json`. 
Устанавливаемв переменную `{{baseUrl}} = http://arch.homework`.

## 5) Примечания
- По умолчанию `order` ожидает `BASE_URL` (в k8s — `http://arch.homework`). 

## 6) Ручной прогон сценариев 
```bash
#Happy path:
CREATE=$(curl -s -XPOST http://arch.homework/order/create \
  -H 'Content-Type: application/json' \
  -H "X-Idempotency-Key: $(uuidgen)" \
  -d '{"items":[{"sku":"A1","qty":1}],"amount":4990,"slot":"2025-11-12T10:00:00Z","customer_id":"u-123"}')
echo "$CREATE"
ORDER_ID=$(echo "$CREATE" | jq -r .order_id)

curl -s http://arch.homework/order/$ORDER_ID

# Негатив (ломаем warehouse и смотрим компенсации → REJECTED):
CREATE2=$(curl -s -XPOST http://arch.homework/order/create \
  -H 'Content-Type: application/json' \
  -H 'X-Fail-Stage: warehouse' \
  -H "X-Idempotency-Key: $(uuidgen)" \
  -d '{"items":[{"sku":"A1","qty":1}],"amount":4990,"slot":"2025-11-12T11:00:00Z","customer_id":"u-123"}')
echo "$CREATE2"
ORDER_ID2=$(echo "$CREATE2" | jq -r .order_id)

curl -s http://arch.homework/order/$ORDER_ID2

#Идемпотентность:
curl -s -XPOST http://arch.homework/order/create \
  -H 'Content-Type: application/json' \
  -H 'X-Idempotency-Key: IDEMP-STATIC-KEY-123' \
  -d '{"items":[{"sku":"A1","qty":1}],"amount":4990,"slot":"2025-11-13T10:00:00Z","customer_id":"u-123"}'

curl -s -XPOST http://arch.homework/order/create \
  -H 'Content-Type: application/json' \
  -H 'X-Idempotency-Key: IDEMP-STATIC-KEY-123' \
  -d '{"items":[{"sku":"A1","qty":1}],"amount":4990,"slot":"2025-11-13T10:00:00Z","customer_id":"u-123"}'
  ```