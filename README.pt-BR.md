<h1 align="center">CoreView</h1>

<p align="center">
  Um painel web leve e self-hosted para monitorar servidores, notebooks e celulares.
</p>

<p align="center">
  <a href="./README.md">English</a> | <a href="README.pt-BR.md">Português</a>
</p>

> ⚠️ Fase de planejamento. O CoreView ainda não tem implementação. O desenho está sendo pesquisado antes de qualquer código ser escrito. Veja `docs/ARCHITECTURE.md` e `docs/RESEARCH.md`.

## Sobre

O CoreView é a ideia de um painel de monitoramento pequeno, modular e self-hosted. Um agente leve em cada dispositivo envia seu estado a um servidor central. O usuário abre o painel para ver o estado atual de cada dispositivo em tempo quase real. Alertas e relatórios periódicos podem ser enviados por email ou Telegram.

O objetivo é uma ferramenta que qualquer pessoa possa hospedar em um servidor doméstico, em uma máquina local ou em uma VPS pequena, sem depender de um setup específico.

## Recursos

Recursos planejados, ainda em pesquisa:

- Mostrar o estado atual de cada dispositivo em um painel web.
- Receber relatórios periódicos de um agente leve em cada dispositivo.
- Classificar estados dos dispositivos, como online, inacessível ou agente parado.
- Enviar alertas e relatórios por email.
- Enviar alertas e relatórios por Telegram.
- Executar servidor e agentes em sistemas operacionais diferentes.

## Requisitos

A definir após a fase de pesquisa. Os alvos planejados são dispositivos Linux, Windows, macOS e Android, além de uma máquina servidora ou VPS para hospedar o painel.

## Instalação

Ainda não disponível. Não há código para instalar na fase atual.

## Uso

Ainda não disponível. A primeira versão utilizável será definida após as decisões de arquitetura em `docs/`.

### Primeira execução

Não se aplica ainda.

### Opções

Não se aplica ainda. As variáveis de configuração estão rascunhadas em `.env.example` e vão mudar com a decisão da stack.

## Estrutura do projeto

```
CoreView/
├── docs/               # notas de arquitetura, estado e pesquisa
├── AGENTS.md           # instruções específicas do projeto para contribuidores/agentes
├── CHANGELOG.md        # notas de versão
└── README.md           # este arquivo
```

## Como funciona

A hipótese de trabalho é simples. Cada dispositivo executa um agente pequeno. O agente conecta para fora, em direção ao servidor do CoreView, então funciona atrás de roteadores domésticos e firewalls. O agente envia heartbeats e informações básicas de saúde. O servidor guarda o último estado conhecido de cada dispositivo e mostra isso no painel. Quando algo precisa de atenção, o servidor envia uma notificação por email, Telegram ou outro canal.

Esse desenho é uma hipótese em estudo, não uma decisão final. Veja `docs/ARCHITECTURE.md` para as perguntas abertas.

## Contribuindo

Encontrou um bug ou tem uma ideia? Abra uma issue depois que o remote no GitHub for criado. Até lá, veja `docs/STATUS.md` para os bloqueios atuais e os próximos passos.

## Licença

A definir antes da primeira versão.
