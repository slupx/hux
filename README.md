# hux - webhook broker

tables:

- targets (target server URLs)
  id: uuid
  name: string
  URL: string

- pipes (contains its unique URL, targets list)
  id: uuid
  url: string

- connections:
  id: uuid
  pipe_id: uuid
  target_id: uuid

- events (recieved webhooks)

- deliveries (mutable delivery records)
  id: uuid
  webhook_events_id: uuid
  status: ("", "", "")

- delivery_attempts (immutable logs):
  ...
