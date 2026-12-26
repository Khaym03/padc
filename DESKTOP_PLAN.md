# Plan: padc desktop

> Estado: **propuesta para evaluar**. Esta rama solo contiene este documento; no hay código todavía.
> Al aprobarse se implementa en esta misma rama y el documento se borra al final, como se hizo con `PADC_PLAN.md`.

## 1. Qué se construye

Una app de Windows para que cualquier colega aplique en Power Automate Desktop (PAD) los flows que genera la IA, sin usar la terminal. Reutiliza `internal/service`, que ya está separado de la CLI y de la TUI. La CLI sigue igual para los agentes; la TUI sigue existiendo.

**Fuera de alcance:** editar código dentro de la app, Power Fx, macOS/Linux y subflows locales (sección 3).

## 2. Stack y estructura

Go · Wails v3.2.0 (v3 es estable desde el 26 oct 2026) · React + TypeScript + Vite · shadcn/ui · Tailwind · Zustand.

```text
cmd/padc/                    CLI + TUI (sin cambios)
cmd/padc-desktop/            main de Wails y frontend/ (React)
internal/desktop/            servicios expuestos a React: flows, ajustes, actualización
internal/steps/              pasos a aplicar en PAD (sale de internal/tui/views/steps.go)
internal/service/            lógica existente
packaging/windows/desktop/   instalador NSIS por usuario
```

- Mismo módulo Go y mismo tag `vX.Y.Z` para CLI y app: una sola versión y un solo release.
- `steps.go` hoy vive dentro de la TUI. Se mueve a un paquete común para que TUI y app calculen los pasos con el mismo código.

## 3. Solo subflows globales

Interpretación usada: "flujos globales" = subflows con alcance **GLOBAL**. Los locales obligan a crear a mano cada entrada y salida en PAD, y ahí se cometen los errores. Las variables de entrada/salida del flow (`Main`) se mantienen.

| Dónde | Cambio |
| :--- | :--- |
| `skills/padc/SKILL.md` | Regla para la IA: todo subflow es GLOBAL, sin `inputs`/`outputs` por subflow en `flow.io.json`, y con nombres de variable únicos porque se comparten en todo el flow |
| `padc check` | Aviso nuevo si un subflow es local o declara parámetros |
| App | Un subflow nuevo son dos pasos: crearlo con ese nombre como global y pegar el código. No se muestran campos de parámetros |
| Flows que ya tienen locales | Se ven y se pueden copiar, con la etiqueta "Local". No se bloquean ni se convierten solos |

## 4. Pantallas

**Title bar propia:** nombre, flow activo, botón de actualización, ajustes y controles de ventana.

**Asistente (solo la primera vez):**

1. Idioma (español / inglés) y tema.
2. Carpeta de flows, con `~/.padc/flows` por defecto.
3. Conectar con PAD: explica que hay que **abrir un flow en el diseñador de PAD** para que la app lo detecte. La pantalla escucha en vivo, muestra lo detectado y el usuario elige cuál agregar. Se puede omitir.

Si más tarde no hay flows, la pantalla principal muestra esa misma explicación.

**Pantallas de trabajo:**

| Pantalla | Qué hace | Ya existe en |
| :--- | :--- | :--- |
| Flow | Pasos en orden: variables, subflows, Main. "Copiar y seguir", solo pendientes, renombrar, exportar | `Status`, `FlowIO`, `Clip`, `Export`, `RenameFlow` |
| Revisión | Errores y avisos por unidad | `Check` |
| Acciones | Buscar en la Action KB y actualizarla | `KBSearch`, `KBShow`, `KBUpdate` |
| Conexiones | Conexiones conocidas y "Aprender del portapapeles" | `Connections`, `Learn` |
| Ajustes | Idioma, tema, carpeta, buscar actualizaciones, versión | nuevo |

También se conservan el paquete de contexto para IA y el modo bootstrap (día 0), dentro del menú del flow.

## 5. Estados

**Go es la única fuente de verdad.** React no calcula estados: recibe una foto completa y la dibuja.

```text
cambia PAD  ─┐
             ├─> Go recalcula ─> evento con foto completa + nº de revisión ─> Zustand ─> React
cambia la IA ┘
```

- Se vigilan dos lugares: las carpetas de PAD (con el `watcher` actual) y la carpeta de flows.
- Cada foto lleva un número de revisión; una más vieja que la actual se descarta.
- Solo se sincronizan los flows que el usuario agregó, no todos los que PAD tenga en caché.
- Zustand, tres stores: `flows` (la foto de Go), `ui` (selección, filtros) y `update`.

**Estados de un paso:**

| Estado | Significa | Cómo se sale |
| :--- | :--- | :--- |
| Pendiente | La IA lo creó o cambió | Copiar |
| Copiado | Está en el portapapeles; falta pegar y guardar en PAD | Guardar en PAD |
| Aplicado | PAD tiene el mismo código | — |
| Cambió de nuevo | La IA lo modificó después de copiarlo | Copiar otra vez |
| PAD más nuevo | Se editó en PAD y no en local | Se trae solo |
| Conflicto | Cambió en ambos lados | El usuario elige: usar local o usar PAD |

- "Copiado" guarda la huella del contenido exacto que se copió. Si la IA regenera el código, la huella deja de coincidir y el paso vuelve a pendiente solo.
- Al guardar en PAD, el paso pasa a "Aplicado" sin pulsar nada (en la TUI hoy se confirma con `e`).
- "Usar PAD" en un conflicto sobrescribe el trabajo local, así que pide confirmación.

## 6. Actualización automática

Mismo comportamiento que Antigravity: se descarga en segundo plano y el title bar muestra **"Reiniciar para actualizar"**. Se usa el updater incluido en Wails v3, sin su ventana (`WindowNone`), contra GitHub Releases.

| Momento | Title bar |
| :--- | :--- |
| Al día o sin internet | Nada |
| Descargando | Progreso discreto |
| Lista | Botón "Reiniciar para actualizar" |
| Falló | Aviso con "Reintentar" y enlace al release |

Revisa al abrir y cada 6 horas. Nunca reinicia sin que el usuario pulse el botón.

Revisando el código del updater de Wails v3.2.0 y el release actual de padc, estos puntos **la romperían si no se atienden**:

1. **Instalaría la CLI encima de la app.** El selector por defecto toma el primer archivo con "windows" y "amd64", y el release ya publica `padc-X.Y.Z-windows-amd64.exe`, que es la CLI. Se usará un selector con el nombre exacto `padc-desktop-X.Y.Z-windows-amd64.exe`.
2. **Necesita una carpeta con permiso de escritura.** El MSI actual instala en `Program Files`. La app se instala por usuario en `%LOCALAPPDATA%\Programs\padc`, sin pedir administrador ni para instalar ni para actualizar.
3. **Sin checksum, instala igual.** Si `checksums.txt` falta o no incluye el archivo, Wails sigue sin verificar. La app rechazará esa actualización.
4. **Límite de 30 segundos por descarga.** Es el valor por defecto del cliente y cortaría en conexiones lentas. Se usará uno más amplio para la descarga.

Las compilaciones de desarrollo (`dev`) no buscan actualizaciones.

## 7. Ajustes necesarios en el código actual

- **Preferencias en archivo propio, `~/.padc/desktop.toml`.** `config.toml` rechaza claves desconocidas: agregar `language` ahí haría fallar a las CLI ya instaladas (v0.3.0 o anterior). La carpeta de flows se sigue leyendo de `config.toml`, para que app, CLI e IA usen la misma.
- **Falso conflicto por el salto de línea final.** Si la IA guarda un `.robin` sin salto de línea al final, `Status` no lo reconoce como igual al de PAD (comprobado con una prueba). Hay que normalizarlo; si no, el paso no llegaría a "Aplicado".
- **Rutas relativas.** `padc.names.json` y `padc.connections.json` se buscan en la carpeta actual, que en una app de escritorio no es predecible. La app usará solo las globales de `~/.padc`.

## 8. Fases

Cada fase va en commits lógicos y termina con algo que se puede probar.

| Fase | Contenido | Se da por buena cuando |
| :--- | :--- | :--- |
| 1. Base común | Paquete `steps`, regla de subflows globales, arreglo del salto de línea | Los tests pasan y la TUI se comporta igual, salvo la regla nueva |
| 2. App mínima + actualización | Ventana, title bar, instalador, release y botón de actualización | Una versión instalada se actualiza a la siguiente en un PC sin administrador |
| 3. Asistente y Flow | Primer inicio, detección en vivo, pasos y estados | Un colega aplica un flow completo sin ayuda ni terminal |
| 4. Resto de funciones | Revisión, Acciones, Conexiones, contexto y bootstrap | Todo lo de la TUI se puede hacer en la app |

La actualización va en la fase 2 a propósito: desde la primera versión instalada, todo lo demás llega a los colegas por ese botón.

**Pruebas:** Go para pasos, estados y selección del archivo de actualización; Vitest para los stores; actualización completa contra un servidor local antes de publicar; prueba manual con PAD real en Windows. CI suma compilar el frontend y la app.

## 9. Riesgos

- **Sin firma de código**, Windows SmartScreen puede avisar al instalar, y una política corporativa podría bloquear la app. El workflow ya admite firma si se configuran los secretos `SIGN_CERT_*`; habría que extenderla a la app.
- **PAD puede reescribir el código al pegarlo** (espacios, formato). Entonces el paso quedaría en conflicto aunque esté bien aplicado. Se comprueba con flows reales al inicio de la fase 3.
- **La detección usa la caché local de PAD**, que puede incluir flows abiertos antes. Se muestran del más reciente al más antiguo.

## 10. Decisiones por confirmar

1. **¿La app instala también la CLI?** Los agentes de IA necesitan `padc.exe`. Propuesta: no en la primera versión; la CLI sigue con su MSI y Ajustes avisa si está desactualizada. Alternativa: incluirla en el instalador, con una actualización más compleja (dos ejecutables).
2. **¿Subflow local es aviso o error?** Propuesta: aviso, para no romper los flows que ya los usan.
3. **¿La regla de "solo globales" aplica también a CLI, TUI y skill?** Propuesta: sí; si la IA sigue generando locales, la app no resuelve el problema.
