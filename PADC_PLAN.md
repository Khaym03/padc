# Plan de Arquitectura y Desarrollo — `padc`

> Documento autocontenido para iniciar el nuevo repositorio **`padc`** (o abrir un nuevo chat con todo el contexto listo).

---

## 1. Contexto y Objetivo del Proyecto

**`padc`** es una herramienta CLI + TUI en **Go** diseñada para el flujo colaborativo en tiempo real entre un **agente de IA** (que consulta documentación, edita código Robin y valida) y un **usuario humano** (que navega con Vim motions, empaqueta al portapapeles con `ControlRepository`, pega en Power Automate Desktop y captura nuevos controles/conexiones).

### Decisiones de alcance cerradas
- **Nombre del proyecto / binario:** `padc`
- **Lenguaje objetivo:** **Classic Robin únicamente** (`$'''...'''`).
- **Fuera de scope:** **Power Fx** (`$fx'...'`, `PowerFxEnabled: true`) queda explícitamente fuera de alcance para mantener el lexer, el validador, el KB embebido y el binario ligeros y precisos.
- **Servidor MCP:** **pospuesto / opcional** para Fase 4. Toda la lógica de negocio vive en `internal/service/` con structs serializables a JSON para que añadir `padc mcp` más adelante sea solo un adaptador fino (~150 líneas) sin refactorizar el core.
- **Filosofía dual:** un solo binario ofrece **TUI interactiva** (cuando se ejecuta sin subcomandos en una TTY) y **CLI headless determinista con `--json`** (para agentes de IA y scripts).

### Flujo colaborativo IA + Humano

```text
  [ Agente IA ]                                  [ Usuario + PAD Designer ]
       │                                                   │
       ├─ padc kb search / show --json                     ├─ TUI `padc` abierta al lado de PAD
       ├─ padc context <flow>                              │    (detecta cambios de la IA en ~250ms
       ├─ edita flows/<flow>/*.robin                       │     y re-valida automáticamente)
       ├─ padc check <flow> --json  ◄── loop hasta 0 err   ├─ `j/k` selecciona subflow MODIFIED ✓
       │                                                   ├─ `y` (yank al portapapeles con appmask)
       │                                                   ├─ Ctrl+A, Ctrl+V en PAD Designer
       │                                                   ├─ (captura UI/conexión nueva -> Ctrl+C)
       └─ lee flow.summary.md actualizado ◄────────────────┴─ `L` (learn-clip -> actualiza .pad/ y resumen)
```

---

## 2. Fuentes, Dependencias e Inspiración

### Base de conocimiento y validación empírica (CC BY 4.0)
- **Repositorio:** [JoeG592/pad-robin-action-kb](https://github.com/JoeG592/pad-robin-action-kb) (licencia **CC BY 4.0**, atribución obligatoria a Joe Green).
- **Estrategia adoptada:** degradar a la IA de "generador de Robin desde memoria" a **rellenador de plantillas (*template filler*)** respaldado por evidencia validada en PAD Designer (versionado en PAD 2.74, build `2.74.00215.26322` al momento de este plan).
- **Archivos clave a reutilizar:**
  - `PAD_Robin_ActionKB.json` (~3 MB raw, ~250 KB con gzip): **1,135 acciones Classic en 46 módulos**, con `actionId`, `module`, `kind`, `selector`, `template`, `golden_example`, `input_params` (incluyendo `enumValues`), `output_params`, `constraints`, `sibling_selectors`, `needs_ui_selector`, `error_handling` (`on_error` + lista exacta de `errors` validados contra ejecuciones cloud).
  - `PAD_Robin_TypeReference.json`: **44 tipos de parámetros** con la sintaxis exacta que PAD acepta.
  - `PROMPT.md`: system prompt *template filler* para adaptar al AI Context Pack.
  - `rules/probe-corpus.json`: **456 probe pastes** reales (con resultado: rechazo silencioso, pegado con error o limpio) para usar como *fixtures* de regresión en `go test ./...`.
  - `marketing/video/tools/check-flows.js`: lógica de validación de rechazos silenciosos a **portar a Go** en `internal/robin/lint_syntax.go` (en el repo original detecta **106/106** rechazos silenciosos y **23/28** errores en pegado).
- **URLs raw estables (los nombres de archivo se mantienen en `main`):**
  - `https://raw.githubusercontent.com/JoeG592/pad-robin-action-kb/main/PAD_Robin_ActionKB.json`
  - `https://raw.githubusercontent.com/JoeG592/pad-robin-action-kb/main/PAD_Robin_TypeReference.json`
  - `https://raw.githubusercontent.com/JoeG592/pad-robin-action-kb/main/PROMPT.md`
  - `https://raw.githubusercontent.com/JoeG592/pad-robin-action-kb/main/rules/probe-corpus.json`

### Inspiración UI/UX y workflow
- **Repositorio:** [webstonehq/tuxedo](https://github.com/webstonehq/tuxedo)
- **Aspectos adoptados:**
  - TUI + CLI `--json` en un único binario estático.
  - Diseño visual minimalista y denso en señal (sin cajas pesadas).
  - **5 temas** + **3 densidades** configurables y persistentes en `config.toml` con hot-reload.
  - **Vim motions de primera clase:** navegación `j`/`k`, conteos (`5j`, `12G`, `5gg`), chords (`gg`, `yy`, `yb`, `yn`, `fe`, `fm`, `fc`, `fa`) con hint discreto en barra inferior, selección visual (`v`/`V`).
  - **Command Palette** (`:` o `Ctrl-P`) fuzzy con ranking (inicio de etiqueta > frontera de palabra > subcadena).
  - **Help overlay** (`?`) centrado y **Theme Picker** (`T`).
  - **Detección instantánea de cambios externos (~250ms)** + *flash notices* no intrusivos en barra inferior.
  - **Escrituras atómicas** (`write-temp → rename`).
  - **`skills/padc/SKILL.md` integrado** en el repo (enseñando a cualquier agente IA a operar `padc --json` correctamente y nunca lanzar la TUI).

### Stack Go recomendado
- **TUI (Charm v2 bajo dominio `charm.land`):**
  - `charm.land/bubbletea/v2` ([github.com/charmbracelet/bubbletea](https://github.com/charmbracelet/bubbletea)) — renderer reescrito tipo `ncurses`, mejor manejo de teclado/modificadores y sin conflictos de I/O con Lip Gloss.
  - `charm.land/bubbles/v2` — listas fuzzy, tablas, viewports, spinners, help.
  - `charm.land/lipgloss/v2` — estilos puros.
- **CLI:** `github.com/spf13/cobra` — subcomandos, flags, `--help`, autocompletado.
- **Configuración:** `github.com/BurntSushi/toml` — `config.toml` en `%USERPROFILE%\.padc\`.
- **Calidad Go:** ejecutar siempre `go fix ./...`, `go vet ./...` y `go test ./...` (local y en CI en `windows-latest`).

---

## 3. Qué Portar del Prototipo (`pad-sync`) vs. Qué Rediseñar

El prototipo experimental (`pad-sync`) ya resolvió y validó el round-trip real con PAD.

### Se porta (limpio y conservando sus tests)
- **Descubrimiento local dual:**
  1. `%LOCALAPPDATA%\Microsoft\Power Automate Desktop\Console\Workspace` (`pData`).
  2. `%TEMP%\PADDebuggerTemp` (`script.robin`).
- **Exportación segura con detección de conflictos:**
  - Registro de hashes en `.pad/sync-state.json` para **nunca sobrescribir silenciosamente** ediciones locales de la IA (requiere `--force` ante `CONFLICT`).
  - Generación de `.pad/controlRepo.appmask`, `ui_controls.summary.json` y `flow.summary.md` (argumentos I/O, subflows, `ConnectionReferences`, literales `appmask['Pantalla']['Control']`).
- **Empaquetador Win32 de portapapeles sin pérdida:**
  - `# [ControlRepository]`, `ControlRepositorySymbols` (`appmask`), `ImageRepositorySymbol` (`imgrepo`), `ConnectionReferences`.
  - Resolución automática de `Connection: 'AUTO'` por `ConnectorId`.
  - Modo **`bootstrap` (Día 0):** imprime checklist de variables/subflows y comenta con `# TODO_CAPTURE_UI` únicamente las líneas que referencian UI elements aún no capturados.
  - **`learn-clip`:** hace merge sin pérdida desde un `Ctrl+C` hecho en PAD Designer, actualiza almacén global y regenera `ui_controls.summary.json` y `flow.summary.md`.
- **Almacén global por usuario:** migrar de `%USERPROFILE%\.pad-sync\` a `%USERPROFILE%\.padc\` (`connections.json`, `names.json`, `config.toml`, `kb/`). Opción `-local` / `--local` para guardar en el proyecto actual cuando se necesite.
- **Reglas oficiales de Análisis Estático de Microsoft PAD:**
  - Variables > 40 chars, parámetros I/O > 25, `IF` anidado > 5, `IF` incompleto, `ON BLOCK ERROR` vacío, `WAIT > 10` por flow, `WAIT > 600s`, acciones inalcanzables, subflows con < 5 acciones habilitadas y recursión entre subflows.

### Se rediseña en `padc`
- **Eliminar el monolito de CLI:** en `pad-sync`, `cmd/pad-sync/main.go` superó las 1,600 líneas mezclando flags, formato de salida y lógica interactiva. En `padc`, **toda la orquestación vive en `internal/service/`** sin depender de `os.Stdout`, `os.Stdin` ni Bubble Tea.
- **Escrituras atómicas:** toda escritura en disco (`sync-state.json`, `.pad/*`, `.robin`, `connections.json`, `names.json`, `config.toml`) pasa por helper atómico `write-temp → rename` para evitar corrupción cuando la IA y `padc` operan en paralelo.
- **Validador unificado de 3 capas:** reemplazar las reglas sueltas del prototipo por un pipeline determinista (`lint_syntax.go` → `lint_kb.go` → `lint_refs.go` + `static_analysis.go`) sobre el mismo lexer/parser Classic.

---

## 4. Estructura de Carpetas del Nuevo Repositorio

```text
padc/
├── cmd/padc/
│   └── main.go                      # Entrypoint mínimo (delega en internal/cli)
├── assets/
│   └── kb/
│       ├── action_kb.json.gz        # PAD_Robin_ActionKB.json (Classic, ~250 KB gzip)
│       ├── type_ref.json.gz         # PAD_Robin_TypeReference.json (Classic)
│       ├── prompt_classic.md        # PROMPT.md adaptado
│       └── LICENSE-CC-BY-4.0.txt    # Atribución obligatoria CC BY 4.0 (Joe Green)
├── skills/
│   └── padc/
│       └── SKILL.md                 # Skill oficial para que agentes IA operen padc --json
├── internal/
│   ├── cli/                         # Comandos Cobra (root sin subcmd + TTY -> lanza TUI)
│   ├── config/                      # config.toml en %USERPROFILE%\.padc\ + hot-reload
│   ├── service/                     # Casos de uso puros (cero dependencias de TUI o stdout)
│   │   ├── flows.go                 # list, export, status, watch
│   │   ├── check.go                 # orquesta las 3 capas de validación
│   │   ├── sync.go                  # clip, clip-bootstrap, learn-clip
│   │   ├── kb.go                    # search, show, update, modules, build-context
│   │   └── store.go                 # conexiones globales y alias de FlowGUIDs
│   ├── kb/                          # Loader embed+caché, índice en memoria, fuzzy ranking, updater
│   ├── robin/                       # Motor Robin Classic unificado
│   │   ├── lexer.go                 # Scanner fiel a Classic ($'''...''', escapes, %...%, comentarios)
│   │   ├── parser.go                # División Main/subflows, sentencias, argumentos, outputs
│   │   ├── lint_syntax.go           # Capa 1: rechazos silenciosos (portado de check-flows.js)
│   │   ├── lint_kb.go               # Capa 2: Action KB (IDs, args, enums, sibling_selectors, ON ERROR)
│   │   ├── lint_refs.go             # Capa 3a: integridad appmask, imgrepo, ConnectionReferences (fuzzy)
│   │   └── static_analysis.go       # Capa 3b: análisis estático oficial Microsoft PAD
│   ├── workspace/                   # Descubrimiento PAD local, pData, sync-state, atomic writes
│   ├── clippack/                    # Empaquetado # [ControlRepository], merge sin pérdida, bootstrap
│   ├── clipboard/                   # Win32 clipboard + stub no-Windows
│   ├── watcher/                     # Vigilancia live (flows/ locales + PAD local, ~250ms)
│   └── tui/                         # Aplicación Bubble Tea v2 inspirada en Tuxedo
│       ├── app.go                   # Modelo raíz, estado global, ticker/watcher, flash notices
│       ├── keymap/                  # Motor Vim: counts (5j, 12G), chords (gg, yb, f*), modos
│       ├── theme/                   # Muted Slate (default), Catppuccin Mocha, Tokyo Night, Gruvbox, Terminal
│       ├── overlay/                 # Command Palette (: / Ctrl-P), Help (?), Theme Picker (T), Confirm
│       └── views/                   # flows.go, check.go, kb.go, connections.go
├── testdata/
│   └── probe-corpus.json            # 456 probes de pad-robin-action-kb para tests de regresión
├── .github/workflows/ci.yml         # go fix, go vet, go test en windows-latest
├── go.mod
├── PADC_PLAN.md                     # Este documento
└── README.md
```

---

## 5. Estrategia de Integración de `pad-robin-action-kb`

### Distribución offline-first + actualización bajo demanda
1. **Embebido comprimido (`//go:embed` + `gzip`):** empaquetar `action_kb.json.gz`, `type_ref.json.gz`, `prompt_classic.md` y `LICENSE-CC-BY-4.0.txt` dentro del binario. Peso añadido: ~250 KB. Funciona 100% offline desde el primer instante.
2. **Caché actualizable (`padc kb update [--tag vX.Y.Z]`):** descarga la última versión (o un tag específico) desde GitHub hacia `%USERPROFILE%\.padc\kb\`, comparando `version` y `pad_build`. Si existe un caché local válido más reciente, tiene prioridad sobre el KB embebido.

### Generador automático de "AI Context Pack" (`padc context`)
Elimina la fricción de filtrar manualmente un JSON de 3 MB antes de pasarlo a una IA. Genera un paquete compacto (a stdout, archivo o portapapeles con `--copy`) que combina:
- Reglas *template filler* (`prompt_classic.md`).
- `TypeReference` mínimo relevante.
- **Solo** los módulos del KB solicitados con `--modules Excel,Text` (o **autodetectados** a partir de los subflows existentes del flow).
- Grounding real del proyecto: literales `appmask[...]`, `imgrepo[...]`, `ConnectionReferences`, variables I/O y lista de subflows desde `.pad/` y `flow.summary.md`.

---

## 6. Motor de Validación en 3 Capas (`internal/robin`)

Cada ejecución de `check` corre de forma determinista sobre el mismo stream de sentencias/tokens:

| Capa | Archivo | Qué valida |
|---|---|---|
| **Capa 1 — `SYNTAX`** | `lint_syntax.go` | Portado de `check-flows.js` (Classic): strings `$'''...'''` multilínea, apóstrofes sin `\'`, `\` antes de `%var%` o cierre `'''` (y `\%`), `%` suelto sin `%%`, `%...%` fuera de string, dos sentencias en una línea, palabras reservadas de PAD como variable o propiedad (`Mail.From` → `Mail['From']`), variables que empiezan con dígito, `ELSE IF (Action ...)`, `CASE` sin operador de comparación, sentencias prohibidas dentro de `ON ERROR` (`IF`, `LOOP`, `SWITCH`, `NEXT ACTION`), cabeceras globales o `FUNCTION` en un subflow pegable, y variables usadas sin definir (incluyendo inputs del flow y variables de otros subflows en modo proyecto). |
| **Capa 2 — `KB`** | `lint_kb.go` | Valida contra el índice Classic (1,135 acciones): existencia del `actionId`, argumentos duplicados o desconocidos (si no existe, inspecciona `sibling_selectors` y **sugiere la variante correcta**), `enumValues` válidos con formato `Module.EnumType.Value`, nombres de outputs (`Name=> Var`), y `error_handling` (`ON ERROR` solo si `on_error: true`, y nombres declarados en `errors` para evitar rechazos en ejecuciones cloud). Excepción limpia para acciones de conectores cloud (`@@connectionDisplayName`, etc.) que no pertenecen al KB de módulos locales. |
| **Capa 3 — `REFS` + `STATIC`** | `lint_refs.go` + `static_analysis.go` | Integridad de `appmask[...]`, `imgrepo[...]` y `ConnectionReferences` (con sugerencias fuzzy ante typos), resolución `Connection: 'AUTO'`, más todas las reglas oficiales de Análisis Estático de Microsoft PAD (variables > 40 chars, I/O > 25, `IF` anidado > 5, `IF` incompleto, `ON BLOCK ERROR` vacío, `WAIT > 10` o `> 600s`, código inalcanzable, subflows < 5 acciones habilitadas, recursión entre subflows). |

### Test de regresión obligatorio
- `internal/robin` debe incluir un test automático que ejecute `testdata/probe-corpus.json` (los **456 probe pastes** reales de JoeG592) y verifique:
  - **100% (106/106)** de detección en rechazos silenciosos.
  - Cobertura equivalente o superior en pegados con error (`23+/28`) y cero falsos positivos inesperados en pegados limpios (`320/322`, donde los 2 documentados usan `\%`).

---

## 7. Diseño UI/UX de la TUI (Bubble Tea v2 + Tuxedo + Vim)

### Estética y ergonomía
- **Cabecera compacta de 1 línea:** `padc` + proyecto activo + versión de Action KB + tabs `[1]..[4]`.
- **Cuerpo split-pane** con bordes hairline sutiles (sin cajas anidadas pesadas).
- **Panel lateral opcional de filtros** (desplegable con `f` / `Tab`) con contadores en vivo (`MODIFIED`, `ERRORS`, `CONFLICT`, o módulos del KB).
- **Barra inferior de 2 líneas:** *flash notice* / hint del chord o count activo + ayuda contextual mínima.
- **5 temas (`T`):** *Muted Slate* (default), *Catppuccin Mocha*, *Tokyo Night*, *Gruvbox*, *Terminal* (respeta paleta del terminal).
- **3 densidades (`D`):** *compact*, *normal*, *comfortable*.
- **Config persistente con hot-reload:** `%USERPROFILE%\.padc\config.toml`.
- **Live External-Edit Detection (~250ms):** cuando la IA edita un `.robin`, `padc` recarga, ejecuta el check de 3 capas en background (`tea.Cmd`) y muestra en barra inferior:
  `● Mail_SendOrder.robin updated · 0 errors · press y to clip`
  Si PAD actualiza `Console\Workspace` o `PADDebuggerTemp`, marca el flujo como `OUTDATED`.

### Keybindings Vim-first

| Tecla / Chord | Acción |
|---|---|
| `j` / `k`, `Ctrl-d` / `Ctrl-u` | Mover selección / media página (soporta conteos: `5j`, `10k`) |
| `gg` / `G` | Ir al inicio / final (soporta conteos: `12G`, `5gg`) |
| `h` / `l` o `Tab` | Cambiar foco entre panel izquierdo (lista) y panel derecho (detalle/diagnósticos) |
| `1` `2` `3` `4` | Cambiar vista: **1 Flows/Sync**, **2 Check**, **3 Action KB**, **4 Connections** |
| `/` (`n` / `N`, `Esc`) | Búsqueda fuzzy en vivo con ranking |
| `:` o `Ctrl-P` | **Command Palette** fuzzy sobre todas las acciones de `padc` |
| `?` | **Help Overlay** centrado con atajos agrupados |
| `v` / `V` | Selección visual múltiple (ej. marcar módulos KB para AI Context o subflows para check) |
| `y` (o `yy`) | **Yank/Clip:** empaqueta el subflow seleccionado con `# [ControlRepository]` al portapapeles |
| `yb` | **Yank Bootstrap (Día 0):** comenta con `# TODO_CAPTURE_UI` controles faltantes |
| `yn` | **Yank Next Modified:** copia el siguiente subflow `MODIFIED` pendiente |
| `L` | **Learn-Clip:** absorbe `appmask`, `imgrepo` y `ConnectionReferences` desde tu último `Ctrl+C` en PAD |
| `e` / `E` | Exportar flujo seleccionado / todos desde PAD local (protegiendo ediciones locales) |
| `c` | Re-ejecutar Check de 3 capas |
| `f` + (`e`/`m`/`c`/`a`) | Chord de filtro rápido: `fe` errores, `fm` modificados, `fc` conflictos, `fa` todos |
| `T` / `D` | Selector de tema / Alternar densidad |
| `q` | Cerrar overlay o salir |

> Mientras espera la segunda tecla de un chord (`g`, `y`, `f`), la barra inferior muestra el hint discreto (ej. `y → [y] clip  [b] bootstrap  [n] next modified`).

### Las 4 vistas principales
1. **`[1] Flows & Sync`:** lista de flows/subflows (`SYNCED`, `MODIFIED`, `CONFLICT`, `OUTDATED`, `✓`/`2E 1W`) a la izquierda; preview rápido, checklist Día 0 si faltan UI elements y acciones `y`/`yb`/`yn`/`L`/`e` a la derecha.
2. **`[2] Check`:** subflows ordenados por gravedad a la izquierda; lista navegable de diagnósticos a la derecha con línea, capa (`SYNTAX`, `KB`, `REFS`, `STATIC`), fragmento de código y sugerencia accionable.
3. **`[3] Action KB`:** búsqueda fuzzy sobre 1,135 acciones Classic (filtrable por módulo con `fm`, selección múltiple con `v`) a la izquierda; ficha completa (`template`, `golden_example`, `input_params` + `enumValues`, `output_params`, `sibling_selectors` navegables con `Enter`, `error_handling`) a la derecha. `y` copia `golden_example`; `x` genera y copia **AI Context Pack**.
4. **`[4] Connections & KB`:** tabla de `ConnectionReferences` globales, alias de FlowGUIDs y estado del Action KB (embebido vs caché local, `u` para actualizar).

---

## 8. Superficie CLI Headless (`--json`) y Contrato para IA

### Convenciones estrictas
- **Códigos de salida:** `0` = éxito, `1` = error de dominio / validación con errores, `2` = error de uso (flags/argumentos inválidos).
- **Salida `--json`:** JSON puro en `stdout`, **nunca** códigos ANSI cuando se pasa `--json`. Errores de dominio en `stderr` con formato JSON estructurado cuando se usa `--json`.
- **No interactivo:** los subcomandos nunca lanzan TUI ni prompts bloqueantes cuando se usan con `--json` (fallan rápido con mensaje claro si falta confirmación o flag).

### Comandos

| Comando | Propósito |
|---|---|
| `padc` (sin args, en TTY) | Abre la TUI interactiva de Bubble Tea v2 |
| `padc status [flow] --json` | Flows disponibles, subflows `MODIFIED`/`CONFLICT`/`OUTDATED` y estado de sync |
| `padc export [flow] [--out ./flows] [--force] --json` | Exporta desde PAD local protegiendo ediciones locales |
| `padc check <flow> [subflow] [--strict] [--json]` | Valida en 3 capas (`layer`, `severity`, `file`, `line`, `rule`, `message`, `suggestion`) |
| `padc kb search <query> [--module M] [--limit N] --json` | Busca acciones/selectores exactos en el KB Classic |
| `padc kb show <actionId> --json` | Ficha completa: `template`, `golden_example`, `input_params`, `enumValues`, `sibling_selectors`, `error_handling` |
| `padc kb modules --json` | Lista los 46 módulos disponibles |
| `padc kb update [--tag vX.Y.Z]` | Descarga/actualiza el KB Classic al caché `%USERPROFILE%\.padc\kb\` |
| `padc context <flow> [--modules M1,M2] [--copy] [--out file]` | Genera el **AI Context Pack** compacto + grounding real del proyecto |
| `padc clip <flow> [subflow] [--bootstrap]` | Empaqueta y copia al portapapeles con `# [ControlRepository]` |
| `padc learn <flow>` | Absorbe `ControlRepository`/`ConnectionReferences` desde el portapapeles |
| `padc connections --json` | Lista conexiones globales en `%USERPROFILE%\.padc\connections.json` |
| `padc alias <guid> <name>` | Asigna nombre legible a un `FlowGUID` |
| `padc watch [flow]` | Vigilancia live en consola (para uso sin TUI) |

### Skill oficial `skills/padc/SKILL.md`
Inspirado en `tuxedo-cli/SKILL.md`, define el protocolo para cualquier agente IA:
1. Descubrir superficie real con `padc --version` y `padc --help`; **nunca** invocar `padc` sin subcomando (no abrir la TUI).
2. Usar siempre `--json` y respetar códigos de salida (`0`/`1`/`2`).
3. Consultar `padc kb search/show --json` antes de escribir acciones o selectores no verificados.
4. Ejecutar `padc check <flow> --json` tras cada edición y corregir errores de Capa 1, 2 y 3 antes de avisar al usuario que ya puede pulsar `y` en la TUI.
5. No editar `.pad/` ni `sync-state.json` a mano; pasar siempre por `padc`.

### Preparación para futuro MCP (Fase 4 opcional)
Como `internal/service/` expone métodos puros (`Status`, `Export`, `Check`, `KBSearch`, `KBShow`, `BuildContext`, `Clip`, `Learn`), añadir `padc mcp` en el futuro solo requiere mapear esos métodos a herramientas MCP (`kb_search`, `kb_show`, `check_flow`, `flow_status`, `build_context`) sin duplicar lógica.

---

## 9. Roadmap por Fases

### Fase 0 — Cimientos del repo `padc`
- [ ] Inicializar módulo Go (`go mod init ...`) en el nuevo repositorio.
- [ ] Configurar `github.com/spf13/cobra`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2` y `github.com/BurntSushi/toml`.
- [ ] Descargar, comprimir con `gzip` y embeber en `assets/kb/`: `action_kb.json.gz`, `type_ref.json.gz`, `prompt_classic.md`, `LICENSE-CC-BY-4.0.txt`.
- [ ] Descargar `testdata/probe-corpus.json` (456 probes).
- [ ] Implementar carga de `config.toml` (`internal/config`).
- [ ] Crear `.github/workflows/ci.yml` ejecutando `go fix ./...`, `go vet ./...` y `go test ./...` en `windows-latest`.

### Fase 1 — Core Headless y Round-Trip
- [ ] Implementar helper de escrituras atómicas (`write-temp → rename`) en `internal/workspace`.
- [ ] Portar desde el prototipo `pad-sync`: `workspace` (`discovery`, `pdata`, `userstore` usando `.padc`), `exporter`, `clippack` (`packer`, `merge`, `bootstrap`), `clipboard` (Win32 + stub), `controls`, `watcher`.
- [ ] Encapsular todo detrás de `internal/service/` (sin acoplar a stdout/TUI).
- [ ] Exponer subcomandos CLI (`status`, `export`, `clip`, `learn`, `connections`, `alias`, `watch`) con `--json` y códigos de salida `0`/`1`/`2`.

### Fase 2 — Action KB + Validador de 3 Capas + AI Workflow
- [ ] Implementar `internal/kb` (loader embed + caché global, updater GitHub, índice en memoria, ranking fuzzy, `BuildContext`).
- [ ] Implementar `internal/robin`:
  - `lexer.go` y `parser.go` para Classic Robin.
  - `lint_syntax.go` (portado de `check-flows.js`).
  - `lint_kb.go` (IDs, args, `sibling_selectors`, `enumValues`, outputs, `error_handling`, exención cloud connectors).
  - `lint_refs.go` (portado de `refs.go` con sugerencias fuzzy).
  - `static_analysis.go` (portado de `static_analysis.go`).
- [ ] Certificar `internal/robin` contra `testdata/probe-corpus.json` (106/106 rechazos silenciosos).
- [ ] Exponer `padc check`, `padc kb search/show/modules/update` y `padc context`.
- [ ] Crear `skills/padc/SKILL.md` y validar el flujo completo con un agente IA.

### Fase 3 — TUI Interactiva estilo Tuxedo (Bubble Tea v2)
- [ ] Implementar `internal/tui/theme` (5 temas + 3 densidades + hot-reload).
- [ ] Implementar `internal/tui/keymap` (counts `5j`/`12G`, chords `gg`/`yy`/`yb`/`yn`/`f*`, visual mode `v`/`V`).
- [ ] Implementar `internal/tui/overlay` (Command Palette `:`/`Ctrl-P`, Help `?`, Theme Picker `T`, Confirm).
- [ ] Implementar las 4 vistas (`Flows & Sync`, `Check`, `Action KB`, `Connections & KB`).
- [ ] Integrar watcher live (~250ms) con auto-check en background y *flash notices*.

### Fase 4 — Distribución y Extras (Opcional)
- [ ] Release automatizado para Windows (binario versionado con `ldflags`; opcionalmente instalador `.msi` o `winget`).
- [ ] Evaluar e implementar `padc mcp` como capa fina sobre `internal/service/` cuando quieras probar integración MCP directa.
- [ ] (Opcional futuro) Utilidades de despliegue programático inspiradas en `PAD_Robin_Deployment_KB.md`.

---

## 10. Checklist de Arranque en el Nuevo Repo / Chat

Cuando abras el nuevo repositorio `padc` y empieces un nuevo chat:
1. Copia este `PADC_PLAN.md` a la raíz del nuevo repo.
2. Si quieres portar rápido los paquetes ya probados del prototipo, ten accesible la carpeta del experimento `pad-sync` (`internal/workspace`, `internal/exporter`, `internal/clippack`, `internal/clipboard`, `internal/controls`, `internal/watcher`, `internal/robin/static_analysis.go`, `internal/robin/refs.go`).
3. Pídele a la IA: *"Lee `PADC_PLAN.md` y ejecutemos la Fase 0"*.
4. En cada cambio de código Go, verificar con:
   ```powershell
   go fix ./...; go vet ./...; go test ./...
   ```
