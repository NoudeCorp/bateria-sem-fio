# Bateria Sem Fio 🔋

![Faixa do Bateria Sem Fio na barra de tarefas: fone com ~69% e mouse com 25%](docs/faixa.png)

**Aplicativo para Windows que mostra a bateria dos periféricos sem fio na barra de tarefas**, sem precisar do programa de cada marca. O “~” indica um valor estimado.

Projeto pessoal de **Igor Barboza Gomes**, com desenvolvimento assistido por IA (Claude): defini o que o app deveria fazer, testei com os meus aparelhos e usei os registros de erro para corrigir cada versão.

## O que ele faz

App leve para Windows que fica na **bandeja da barra de tarefas** (perto do relógio) e mostra a **% de bateria dos periféricos sem fio**: mouse, teclado, fone/headset e controle. Ele tenta ler sozinho por **8 métodos diferentes**. Quando não consegue, tem um **diagnóstico guiado** que descobre onde está a bateria e ensina o app a ler aquele modelo.

- Um ícone para **cada dispositivo**, com o desenho do periférico em estilo contorno (mouse, teclado, headset, controle) e a **porcentagem embaixo**. Por padrão é branco na barra escura e preto na clara; no menu dá pra ligar a **porcentagem colorida** (verde / amarelo / vermelho).
- Opção de um ícone só, com o dispositivo de menor bateria
- **Notificação** quando a bateria chega ao limite escolhido (10/15/20/30%) e de novo em 5%
- **Iniciar com o Windows**
- Um único `.exe`, sem instalar nada e sem telemetria. O diagnóstico roda numa página local, que só este computador acessa.

## Como ele lê a bateria (em ordem)

| # | Método | O que cobre |
|---|---|---|
| 1 | **Logitech HID++ 2.0** | Receptores Lightspeed, Unifying e Bolt, cabo e Bluetooth. Mouses, teclados e headsets G (G305, G502, G Pro, MX Master, MX Keys, G733, G935, Pro X…) |
| 2 | **Razer** (protocolo do OpenRazer) | Qualquer mouse, teclado ou headset Razer sem fio, sem lista de modelos: os com fio só respondem “não suportado” |
| 3 | **Receitas** (`devices.json`) | SteelSeries Arctis 1/7/7+/9/Pro/Nova 3P/5/7/Pro, Corsair Void/HS, HyperX Cloud II Wireless/Stinger 2 Wireless/Alpha Wireless/Cloud III Wireless/Flight e **Pulsefire Dart**, FIFINE HT6, MCHOSE X9, SteelSeries Aerox 3/5/9, Prime e Rival 3/650 Wireless, **Attack Shark X11 / X11 SE / R1 / X6 / R5 Ultra**, **Lamzu Atlantis (Mini 4K, Mini, Mini Pro, OG V2…)**, **Havit Houyi-M4 Pro / Pro X** (receptor), DualSense e DualShock 4. Também entram aqui as **receitas que você ensinar no diagnóstico** |
| 4 | **Bateria HID padrão** | Qualquer aparelho que declare o campo padrão de bateria do USB (o mesmo que o Linux lê automaticamente), de qualquer marca |
| 5 | **Logitech G HUB** | Se o G HUB estiver aberto, lê o que ele informa |
| 6 | **XInput** | Controles Xbox e headsets ligados neles (aproximado: 4 níveis) |
| 7 | **Bluetooth (Windows)** | A mesma % que aparece em Configurações → Bluetooth: fones, mouses, teclados |
| 8 | **Bluetooth LE (GATT)** | Lê direto o serviço de bateria padrão quando o Windows não mostra |

### Marcas com orientação específica (`brands.json`)

Algumas marcas não têm uma receita de leitura, mas o diagnóstico reconhece e explica o que fazer:

- **Wooting**: os teclados (60HE, 80HE, Two HE…) são **só com fio** e não têm bateria. O app reconhece e não perde tempo tentando ler.
- **Fallen** (Pantera Pro, Morcego, Falcão, headset Morcego Pro): o protocolo dos receptores não é público. No **Bluetooth** a bateria vem automaticamente pelo Windows. No **2.4 GHz**, use “Testar protocolos conhecidos” e “Gravar e aprender”, e mande o relatório para virar receita oficial.

### Estimativa (aparelhos cujo receptor não informa a bateria)

Alguns receptores simplesmente não repassam a bateria pro PC (ex.: **Havit Fuxi-H3** no 2.4 GHz). Pra esses, o app **estima**:

1. A **leitura real** vem do Bluetooth: use o fone no Bluetooth de vez em quando, ou clique em **"Carreguei o … (marcar 100%)"** no menu depois de carregar.
2. No receptor, o app conta o fone como ligado enquanto o receptor está no PC e **desconta a bateria pelo tempo de uso**, partindo da duração de fábrica (23 h no Fuxi-H3). Como o receptor continua aparecendo mesmo com o fone desligado, use **"Desliguei o … (pausar estimativa)"** no menu quando desligar só o fone; a pausa sai sozinha ao recolocar o receptor ou ao ligar no Bluetooth (ou clique de novo).
3. Toda vez que uma leitura real chega, ele compara com a estimativa e **aprende quanto a sua bateria dura de verdade**.

Aparece como **~45%** na barra (o “~” indica estimativa) e os avisos de bateria baixa funcionam normalmente. Não conta tempo com o PC desligado/suspenso, com o receptor fora do PC nem com a pausa marcada.

Quando o mesmo aparelho aparece por mais de um método, vale o mais confiável. Valores com `~` são aproximados: o aparelho só informa faixas.

## Não apareceu? Use o diagnóstico

Clique no ícone → **“Não achou seu periférico? Diagnosticar...”**. Abre uma página no navegador com o passo a passo:

1. **Identificar pelo receptor:** você tira e recoloca o receptor USB, e o app descobre qual dos dispositivos é o seu.
2. **Testes automáticos:**
   - *seguro (só leitura):* campo padrão de bateria, relatórios que o aparelho declara e escuta passiva
   - *protocolos conhecidos:* envia as consultas de bateria de outras marcas que usam o mesmo tipo de chip. Muitos fones genéricos são “clones” de outros. Se algum funcionar, é só clicar em **Usar**.
3. **Gravar e aprender:** o app grava o que o receptor envia enquanto você liga e desliga o fone, informa a % que ele diz e conecta e desconecta o carregador. Depois mostra os **candidatos** (“byte 2 vale 71, bate com os 70% que você informou e foi diminuindo”), e com um clique vira uma receita.
4. **Receita manual:** se você já sabe em qual byte está a bateria, monta a receita ali mesmo, testa e salva.
5. **Relatório:** se nada der certo, baixe o relatório (só bytes técnicos) e mande pra quem for adicionar o suporte.

As receitas aprendidas ficam em `%APPDATA%\BateriaSemFio\devices.json`. Dá pra **compartilhar com os amigos**: quem tem o mesmo modelo é só copiar o arquivo pra mesma pasta.

**Limite honesto:** se o receptor nunca envia a bateria pro PC (o fone só avisa com bipe), nenhum programa consegue ler. O diagnóstico pelo menos confirma isso.

## Como usar

1. Abra o `BateriaSemFio.exe`. Em notebooks com Snapdragon, use o `BateriaSemFio-ARM64.exe`.
2. Se aparecer o aviso do SmartScreen, clique em **Mais informações → Executar assim mesmo**. Isso acontece com qualquer programa sem assinatura digital paga.
3. No Windows 11 o ícone costuma ficar escondido na setinha `^`. Clique com o botão direito no ícone → *Fixar ícones na barra de tarefas...* → ative **Bateria Sem Fio**.
4. Menu → **Iniciar com o Windows**.

## Formato das receitas

```json
{
  "name": "Meu Headset", "kind": "Headset",
  "vid": "0x1234", "pids": ["0x5678"], "interface": 3, "usagePage": "0xFF00",
  "mode": "listen",
  "parsers": [{
    "expect": ["05"],
    "battery":  { "byte": 2, "validMax": 100 },
    "charging": { "byte": 3, "values": [1] }
  }]
}
```

- `mode`: `"listen"` só escuta o que o aparelho manda. Sem ele, o app envia os `commands` e lê a resposta.
- `commands`: `{ "send": "06 18" }`, que é um output report (o 1º byte é o Report ID, `00` = sem ID), ou `{ "via": "getFeature", "reportId": 5 }`. Também aceita `"expect"` (prefixo da resposta, `??` = qualquer byte), `"timeoutMs"` e `"delayMs"`.
- Campos (`battery`, `charging`, `offline`): `byte`, `len` (1 ou 2), `bigEndian`, `mask`, `shift`, `min`/`max` (escala para 0–100), `mul`/`add`, `voltage` (mV → %), `values`, `validMax`, `cmd` (qual resposta usar).
- Os índices seguem a convenção do hidapi: quando o aparelho não usa Report ID, o byte 0 de leitura já é o primeiro dado. Assim os protocolos do HeadsetControl e do rivalcfg entram com os mesmos números.

## Compilar

Precisa só do [Go](https://go.dev/dl/) 1.22+, sem dependências externas: rode o `build.bat`, ou

```sh
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o BateriaSemFio.exe .
go test ./...   # testes das partes que não dependem do Windows (desenho, estimativa)
```

| Arquivo | Função |
|---|---|
| `main.go`, `icon.go` | Bandeja, menu, avisos, desenho dos ícones |
| `device.go` | Junta todos os métodos e remove duplicados |
| `hid.go` | Camada HID genérica (enumerar, ler e escrever relatórios) |
| `logitech.go`, `razer.go`, `hidstd.go`, `ghub.go`, `xinput.go`, `bluetooth.go` | Cada método de leitura |
| `defs.go`, `devices.json` | Motor de receitas e receitas embutidas |
| `diag.go`, `ui.html` | Diagnóstico guiado |
| `brands.go`, `brands.json` | Marcas reconhecidas e orientações |
| `settings.go` | Configurações, iniciar com o Windows, log |
| `bar.go`, `bar_render.go` | Faixa "desenho + %" na barra de tarefas (arrastável, tamanho ajustável) |
| `glyph.go`, `fontdata.bin`, `tools/gen_font.py` | Ícones Lucide e algarismos da fonte Inter (gerados com `python3 tools/gen_font.py > fontdata.bin`) |
| `estimate.go`, `estimate_core.go` | Estimativa para receptores que não informam a bateria (ex.: Havit Fuxi-H3), com pausa manual |

## Licença e créditos

Distribuído sob a **GPL-3.0** ([LICENSE](LICENSE)). O app foi escrito em Go para este projeto, mas os protocolos de leitura da bateria foram adaptados de projetos abertos. O campo `origin` de cada receita em `devices.json` diz de onde ela veio.

| Projeto | Usado em | Licença |
|---|---|---|
| [HeadsetControl](https://github.com/Sapd/HeadsetControl) | Headsets SteelSeries, Corsair, HyperX e outros | GPL-3.0 |
| [LGSTrayBattery](https://github.com/andyvorld/LGSTrayBattery) | Logitech G HUB | GPL-3.0 |
| [OpenRazer](https://github.com/openrazer/openrazer) | Aparelhos Razer | GPL-2.0 ou posterior |
| Driver `hid-playstation` do Linux | DualSense e DualShock 4 | GPL-2.0 ou posterior |
| [OpenMouse](https://github.com/OpenMouse-Project/mouse-protocol) | Lamzu e Attack Shark | AGPL-3.0 (essas receitas continuam sob ela) |
| [rivalcfg](https://github.com/flozz/rivalcfg) | Mouses SteelSeries | WTFPL |
| [attackshark-battery-windows](https://github.com/daeoxide/attackshark-battery-windows) e [attackshark-battery-bridge](https://github.com/maxboeer/attackshark-battery-bridge) | Attack Shark | MIT |
| [BatteryWidget](https://github.com/hitzjano/BatteryWidget) e [pulsedart](https://github.com/Kota0674/pulsedart) | HyperX | MIT |
| ASX11-Battery, de flugeru | Attack Shark (consulta) | Não verificada |
| [Lucide](https://lucide.dev) | Ícones | ISC |
| [Inter](https://rsms.me/inter/) | Números, pré-renderizados por `tools/gen_font.py` | SIL OFL 1.1 |

Os textos das licenças estão em [`LICENSES/`](LICENSES/). Os nomes das marcas pertencem aos seus donos, e este projeto não tem ligação com elas.
