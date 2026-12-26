<p align="center">
  <img src="assets/logo.jpeg" width="160" alt="Logotipo do CoreView">
</p>

<h1 align="center">CoreView</h1>

<p align="center">
  Um painel web leve e self-hosted para monitorar servidores, notebooks e celulares.
</p>

<p align="center">
  <a href="./README.md">English</a> | <a href="README.pt-BR.md">Português</a>
</p>

> ⚠️ Em desenvolvimento ativo. A API do servidor, o painel gráfico web embutido e o agente Linux/Windows existem e são testados. Veja `docs/ARCHITECTURE.md` e `docs/RESEARCH.md`.

## Sobre

O CoreView é um sistema de monitoramento pequeno, modular e self-hosted. Um agente leve em cada dispositivo envia seu estado a um servidor central. Alertas e relatórios periódicos serão enviados por email ou Telegram.

O objetivo é uma ferramenta que qualquer pessoa possa hospedar em um servidor doméstico, em uma máquina local ou em uma VPS pequena, sem depender de um setup específico.

## Recursos

Implementado na base:

- Inscrever dispositivos com código de pareamento de uso único e chave Ed25519 por dispositivo.
- Receber relatórios assinados de cada agente via HTTPS.
- Reportar a cada 1 segundo por padrão; o intervalo é uma configuração do servidor que o agente obedece.
- Guardar os relatórios em um único arquivo SQLite (modo WAL).
- Revogar um dispositivo na hora pela API de administração.
- Avaliar regras de alerta, acompanhar incidentes (ack/snooze/silence) e entregar notificações via Telegram, relay SMTP ou webhook.
- Gerar resumos diários e semanais, e pingar um dead-man switch externo opcional.
- Entrar no painel com senha de conta (Argon2id + sessões no servidor); o token de administrador continua para API/scripts.
- Usar o painel gráfico web embutido (temas claro/escuro/sistema, cores de destaque personalizáveis, interface em Inglês/Português, seletor de dispositivos com indicador de atividade, gráficos SVG interativos, linha do tempo, incidentes, regras de alerta, pareamento por QR Code e configurações).
- Usar o aplicativo desktop Tauri v2 (`apps/desktop/`) no Linux e Windows com bandeja do sistema, inscrição local do `coreview-agent`, controle do serviço no boot e painel viewer somente leitura (publicado em instaladores `.deb`, `.AppImage`, `.msi` e NSIS com `coreview-agent` embutido).
- Usar o aplicativo Android em Kotlin/Compose (`android/`, `#15`, interface em `en`/`pt-BR`) com telemetria em background via WorkManager (Foreground Service opt-in), identidade Ed25519 protegida por Keystore, inscrição via QR Code e painel viewer somente leitura; atribua o perfil Android (`android_economical` / `android_fgs`) no Admin Web em **Configurações → Dispositivos**.

Ainda planejados:

- Medição de lacunas em múltiplos dias em aparelhos Android físicos (`#15`).
- Configuração das chaves de assinatura GPG/Authenticode/Android pelo mantenedor.

## Requisitos

- Go 1.27 ou superior apenas para compilar a partir do código (arquivos de release não exigem toolchain).
- Linux ou Windows para o servidor e o agente. macOS e iOS não são suportados.
- Uma máquina servidora ou VPS para hospedar o CoreView. Os agentes precisam alcançar o servidor, por exemplo pela LAN ou por uma VPN como o Tailscale.

## Instalação

### A partir de um arquivo de release ou instalador VPS (recomendado no Linux)

Em uma VPS Linux, execute o instalador CLI interativo do
[release mais recente](https://github.com/Leandro-74/CoreView/releases)
após verificar o checksum no `SHA256SUMS`. Ele guia a configuração de
acesso (IP público + HTTPS automático via Caddy/`sslip.io`, domínio
próprio, Tailscale Serve, proxy reverso existente, loopback ou HTTP
direto), regras opcionais no UFW e inscrição automática da própria VPS
(`device_class=server`); executá-lo novamente faz backup do SQLite e
atualiza com segurança:

```bash
curl -fsSLO https://github.com/Leandro-74/CoreView/releases/latest/download/install-vps.sh
curl -fsSLO https://github.com/Leandro-74/CoreView/releases/latest/download/SHA256SUMS
grep 'install-vps.sh' SHA256SUMS | sha256sum -c -
chmod +x install-vps.sh
sudo ./install-vps.sh
```

Para execução não interativa, passe flags como `--non-interactive`,
`--caddy-sslip`, `--caddy-domain <host>`, `--tailscale-serve`,
`--configure-firewall` e `--enroll-self`.

Ou baixe o arquivo para o seu sistema/arquitetura mais o `SHA256SUMS`,
verifique, descompacte e rode `./install-vps.sh` (ou instale manualmente):

```bash
sha256sum -c SHA256SUMS
tar xzf coreview-vX.Y.Z-linux-amd64.tar.gz
cd coreview-vX.Y.Z-linux-amd64
./coreview version        # conferência rápida: imprime a versão do release
```

Instalação manual do serviço systemd (o arquivo traz `install-vps.sh`, a
unidade e um exemplo de env):

```bash
id coreview >/dev/null 2>&1 || sudo useradd --system --home /var/lib/coreview coreview
sudo install -m 0750 -o coreview -g coreview -d /var/lib/coreview
sudo install -m 0755 -d /etc/coreview
sudo install -m 0755 coreview coreview-agent /usr/local/bin/
sudo install -m 0644 coreview.service /etc/systemd/system/
sudo install -m 0600 server.env.example /etc/coreview/server.env
sudoedit /etc/coreview/server.env   # defina COREVIEW_ADMIN_TOKEN
sudo systemctl daemon-reload && sudo systemctl enable --now coreview
```

Depois abra `http://127.0.0.1:8080` localmente ou via túnel SSH para a configuração inicial. Em cada dispositivo, inscreva o agente e instale o serviço dele (veja [Opções](#opções)); no Windows, baixe o arquivo windows/amd64, verifique os checksums, inscreva e rode `coreview-agent.exe service install` em prompt elevado. Deployment via Docker Compose, TLS, atualizações e verificação de assinatura: veja [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

### A partir do código-fonte

Clone o repositório e compile os dois binários:

```bash
git clone <url-do-repositorio>
cd CoreView
CGO_ENABLED=0 go build -o bin/coreview ./cmd/coreview
CGO_ENABLED=0 go build -o bin/coreview-agent ./cmd/coreview-agent
```

## Uso

Inicie o servidor. Ele escuta em loopback por padrão e exige um token de administrador via variável de ambiente:

```bash
COREVIEW_ADMIN_TOKEN='choose-a-long-random-token' ./bin/coreview serve -listen 127.0.0.1:8080 -data-dir data
```

Crie um código de pareamento de uso único pelo painel web (`+ Adicionar dispositivo`) ou pela API de administração. O código é mostrado uma única vez:

```bash
curl -X POST -H "Authorization: Bearer $COREVIEW_ADMIN_TOKEN" http://127.0.0.1:8080/api/v1/admin/enrollments
```

Execute em cada dispositivo para inscrever e começar a reportar:

```bash
COREVIEW_ENROLL_CODE='<one-time-code>' ./bin/coreview-agent enroll -server http://127.0.0.1:8080
./bin/coreview-agent run
```

### Primeira execução

1. Inicie o servidor com um `COREVIEW_ADMIN_TOKEN` forte.
2. Abra `http://127.0.0.1:8080/` no navegador e crie a conta inicial de administrador.
3. Clique em **Adicionar dispositivo** no painel para gerar um QR Code / código de pareamento único (ou chame a API acima).
4. Execute `enroll` e `run` em cada dispositivo, passando o código via `COREVIEW_ENROLL_CODE`. Ele reporta a cada segundo por padrão.
5. Ajuste o intervalo de envio, regras de alerta, relatórios agendados, tema e cor de destaque em **Configurações** no painel (ou via `PUT /api/v1/admin/settings`).

### Backup e restauração

```bash
./bin/coreview backup -data-dir data -out data/backup.db
./bin/coreview restore -data-dir data -in data/backup.db  # pare o servidor antes
```

Backup é uma cópia consistente via `VACUUM INTO` (nunca cópia ingênua do banco WAL ativo); a restauração valida a integridade antes de substituir `coreview.db`. Com o servidor em execução, a retenção também roda a cada hora: relatórios brutos 7 dias, rollups de 5 minutos 90 dias, rollups horários 24 meses.

### API de leitura

Todos os endpoints abaixo exigem o token de administrador e expõem o estado derivado (veja `docs/CONTRACT.md`):

- `GET /api/v1/devices` — dispositivos com estado de contato, causa e última vez visto (`?state=`, `?limit=`, `?offset=`)
- `GET /api/v1/devices/{id}` — estado do dispositivo mais o relatório mais recente
- `GET /api/v1/devices/{id}/reports` — histórico bruto de relatórios (`since`, `until`, `order`, `limit`, `offset`)
- `GET /api/v1/devices/{id}/timeline` — eventos de linha do tempo derivados e gravados

### Notificações

Os canais são configurados somente por variáveis de ambiente (segredos nunca entram no banco nem em logs; veja `.env.example` para a lista completa):

```bash
export COREVIEW_TELEGRAM_BOT_TOKEN=...
export COREVIEW_TELEGRAM_CHAT_ID=...
export COREVIEW_SMTP_HOST=smtp.example.com
export COREVIEW_SMTP_FROM=coreview@example.com
export COREVIEW_SMTP_TO=ops@example.com
export COREVIEW_WEBHOOK_URL=https://hooks.example.com/coreview
export COREVIEW_WEBHOOK_SECRET=...
```

SMTP é apenas cliente para o seu relay externo (STARTTLS esperado). Webhooks carregam assinatura HMAC e um ID de evento estável, e destinos privados/loopback são bloqueados, salvo `COREVIEW_WEBHOOK_ALLOW_PRIVATE=1` para um receptor confiável na LAN. A entrega tenta novamente com backoff; veja a saúde em `GET /api/v1/notify/channels` ou teste um canal com `POST /api/v1/notify/channels/{type}/test`.

### Relatórios e dead-man switch

Ative os relatórios agendados com `PUT /api/v1/admin/report-settings` (`enabled`, `timezone` IANA, `daily_hour`, `weekly_weekday` 1=seg..7=dom, `weekly_hour`). Resumos vencidos entram na mesma caixa de saída/canais como HTML+texto; incidentes suprimidos por manutenção são excluídos. Para o watchdog externo dead-man, defina (somente env; a URL guarda um token secreto e nunca vai para logs):

```bash
export COREVIEW_DEADMAN_URL=https://hc-ping.example/<token>
export COREVIEW_DEADMAN_INTERVAL_MINUTES=60
```

### Autenticação do painel

Contas de navegador são separadas das credenciais dos agentes e do token bearer de administrador (que continua credencial de API/scripts):

- Somente na primeira execução: `POST /api/v1/auth/setup` com `{"username":"...","password":"..."}` (senha de 8–256 caracteres com maiúscula, minúscula, dígito e caractere especial) cria a primeira conta e um cookie de sessão; chamadas seguintes recebem `409`.
- `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me` e `POST /api/v1/auth/password` (confere a senha atual e rotaciona as demais sessões, inclusive tokens viewer de aplicativos).
- Aplicativos clientes podem solicitar uma sessão somente-leitura `viewer` (`"scope": "viewer"` em `POST /api/v1/auth/login`), recebendo um token bearer opaco (30 dias absoluto / 7 dias de inatividade) para ler dispositivos, relatórios, linha do tempo, incidentes e `GET /api/v1/viewer/config`, recebendo `403` em todas as rotas administrativas e de mutação.
- Sessões de navegador ficam no servidor (somente hashes dos tokens), com expiração absoluta de 7 dias / inatividade de 24 horas, cookies `HttpOnly` + `SameSite=Lax`; `Secure` sob TLS, com `COREVIEW_COOKIE_SECURE=1` ou via `X-Forwarded-Proto` quando `COREVIEW_TRUST_FORWARDED_PROTO=1` atrás do seu próprio proxy.
- Mutações pelo navegador devem enviar o cabeçalho `X-CoreView-Request: 1` (defesa CSRF); pedidos com token bearer são isentos.
- Login tem limite por IP e por conta, com erros genéricos. Enrollment/ingest dos agentes (Ed25519) não muda.

### Opções

- **Servidor `-listen`**: endereço de escuta. HTTP puro fora de loopback é recusado, a menos que certificados TLS estejam configurados ou `COREVIEW_ALLOW_PLAINTEXT_HTTP=1` seja definido explicitamente, por exemplo atrás de um proxy reverso com TLS.
- **Servidor `-data-dir`**: diretório com o banco de dados SQLite.
- **Servidor `-tls-cert-file` / `-tls-key-file`**: servir HTTPS diretamente.
- **Agente `-server`**: URL base do servidor. Guardada na inscrição; `-data-dir` muda onde ficam a chave do dispositivo e a fila offline.
- **Agente `-interval-seconds`**: fixar um intervalo local; `0` segue a configuração do servidor.
- **Agente `service install|uninstall|status`**: instalar o agente como serviço de inicialização (systemd no Linux — unidade de sistema por padrão, `-user` para unidade de usuário; Serviço do Windows no Windows, início automático atrasado). Inscreva primeiro com o mesmo `-data-dir` que o serviço usará (padrões: `/var/lib/coreview-agent` no sistema Linux, `~/.config/coreview-agent` com `-user`, `C:\ProgramData\CoreView\Agent` no Windows); instalar/desinstalar são idempotentes (reinstalar reinicia um serviço já ativo para aplicar novas opções), `service status` no Windows funciona sem elevação e o modo serviço do Windows rotaciona `agent.log` em 5 MiB. A unidade de sistema Linux é isolada (`ProtectSystem=strict`, `ProtectHome=true`, `PrivateTmp=true`): mantenha o binário e o diretório de dados fora de `/tmp` e `/home`, ou use `-user`.

## Estrutura do projeto

```
CoreView/
├── android/              # aplicativo Android Kotlin/Compose (agente WorkManager, QR, painel somente leitura)
├── apps/desktop/         # aplicativo desktop Tauri v2 (bandeja, controle de serviço, painel somente leitura)
├── cmd/coreview/         # binário do servidor (API e painel web embutido)
├── cmd/coreview-agent/   # binário do agente (Linux/Windows)
├── internal/protocol/    # tipos da comunicação e assinatura Ed25519
├── internal/store/       # armazenamento SQLite (WAL, escritor único)
├── internal/server/      # API HTTP: inscrição, ingestão, configurações
├── internal/agent/       # inscrição, loop de relatórios, fila offline
├── internal/collector/   # métricas do host (CPU, memória, disco, rede, uptime)
├── docs/                 # notas de arquitetura, estado e pesquisa
└── README.md             # este arquivo
```

## Como funciona

Cada dispositivo executa um agente pequeno. O agente conecta para fora, em direção ao servidor do CoreView, então funciona atrás de roteadores domésticos e firewalls. Na inscrição, o agente gera seu próprio par de chaves Ed25519; a chave privada nunca sai do dispositivo. Cada relatório é assinado com essa chave, e o servidor rejeita relatórios com assinatura inválida, duplicados ou de dispositivos revogados.

O agente reporta a cada segundo por padrão, seguindo o intervalo configurado no servidor. Se o servidor ficar inacessível, os relatórios são guardados numa fila local limitada e enviados quando a conexão volta. O servidor guarda o último estado conhecido de cada dispositivo. Quando os relatórios param, o estado honesto é “sem contato desde HH:MM”: do lado do servidor, desligado, sem rede, suspenso e agente parado parecem iguais ao vivo. As decisões detalhadas estão em `docs/ARCHITECTURE.md` e `docs/RESEARCH.md`.

## Contribuindo

Encontrou um bug ou tem uma ideia? Abra uma issue em [GitHub Issues](https://github.com/Leandro-74/CoreView/issues). Veja `docs/STATUS.md` para o estado atual de verificação e os próximos passos.

## Licença

Licenciado sob a Licença Apache, versão 2.0. Veja [LICENSE](LICENSE) para o texto completo.
