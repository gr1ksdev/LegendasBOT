# shadow

Ferramentas para comparar o comportamento da v2 com a v3 durante a transição:

- **record**: proxy HTTP que grava os updates recebidos (com redaction de dados sensíveis) e repassa ao webhook da v2.
- **replay**: reenvia os updates gravados para um webhook alvo (v2 para baseline, v3 para comparação).
- **mockapi**: servidor falso da Bot API que registra as chamadas de saída do bot em JSONL.
- **diff**: compara dois registros de chamadas de saída e aponta divergências.

## Fluxo sugerido

```sh
# 1. Grave updates reais da v2 (aponte o webhook para o proxy)
shadow record -listen :7001 -upstream http://localhost:7000 -dir ./shadow-data

# 2. Replay na v3 local
shadow replay -target http://localhost:7002/webhook -secret "$TELEGRAM_WEBHOOK_SECRET" -dir ./shadow-data

# 3. Suba o mock da Bot API e aponte a v3 para ele (base URL configurável na v3)
shadow mockapi -listen :7003 -log ./shadow-data/botapi-v3.jsonl

# 4. Compare as chamadas de saída da v2 e da v3
shadow diff -a ./shadow-data/botapi-v2.jsonl -b ./shadow-data/botapi-v3.jsonl
```

## Notas

- O `record` não exige mudança no código da v2: basta usar `MODE=webhook` com `APP_URL` apontando para o proxy (a URL derivada é `APP_URL/webhook`).
- A captura de saída (`mockapi`) exige que o bot use uma base URL configurável da Bot API. A v2 não tem essa opção hoje; a v3 nasce com ela.
- Campos voláteis (`message_id`, `date`, `random_id`) são ignorados no `diff`.
- Updates gravados contêm conteúdo de mensagens, mas credenciais, telefones e IDs de pagamento são substituídos por `<redacted>`.
