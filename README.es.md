# Limitly

> **know your limits**

**Un solo panel de terminal con los límites de uso de tus CLIs de IA** — Claude Code, Codex, Antigravity, Grok y GitHub Copilot — con porcentajes y tiempos de reset en vivo, detectados automáticamente en tu equipo.

[![npm](https://img.shields.io/npm/v/@mkdev82/limitly?label=npm&color=444)](https://www.npmjs.com/package/@mkdev82/limitly) [![release](https://img.shields.io/github/v/release/MarkDev82/limitly?color=444)](https://github.com/MarkDev82/limitly/releases/latest) [![licencia: MIT](https://img.shields.io/badge/licencia-MIT-444)](LICENSE)

[Web](https://limitly.markelicedo.site) · [English](README.md)

![vista de uso de limitly](docs/usage.png)

Si trabajas con varios agentes a la vez, cada uno con su ventana de 5 horas, su tope semanal y su hora de reset, `limitly` los junta en una pantalla. Tiene el aspecto y el manejo de las CLIs de IA que ya usas: panel a ventana completa que se ajusta al terminal, control con teclado **y** ratón, y una pestaña de ajustes para elegir qué ver.

## Instalación

**Windows 10/11** — una línea en PowerShell (sin permisos de administrador; funciona en Windows PowerShell 5.1 y PowerShell 7):

```powershell
irm https://raw.githubusercontent.com/MarkDev82/limitly/main/install.ps1 | iex
```

Abre un terminal nuevo y ejecuta:

```powershell
limitly
```

El instalador descarga la release, verifica su SHA-256, instala en `%LOCALAPPDATA%\Programs\limitly` y añade esa carpeta a tu PATH de usuario. Vuelve a ejecutarlo para actualizar. Si tienes la herramienta con su nombre antiguo, **cleanusage**, este mismo comando la sustituye: se quita el programa viejo y su entrada del PATH, y tus ajustes pasan al nuevo. Para desinstalar: `$env:LIMITLY_UNINSTALL=1; irm https://raw.githubusercontent.com/MarkDev82/limitly/main/install.ps1 | iex`.

También: `npm install -g @mkdev82/limitly` (o `npx @mkdev82/limitly` para probarlo; sirve con pnpm y yarn), `scoop bucket add limitly https://github.com/MarkDev82/scoop-limitly; scoop install limitly`, `winget install MarkDev82.limitly`, `go install github.com/MarkDev82/limitly/cmd/limitly@latest`, o descargar el archivo de tu plataforma desde [Releases](https://github.com/MarkDev82/limitly/releases).

> macOS y Linux: el código es multiplataforma y las releases incluyen binarios para ambos, pero de momento solo Windows está probado y tiene instalador.

## Uso

| | |
|---|---|
| `tab` / `shift+tab`, `←` `→` | pestaña anterior / siguiente: **Usage · Tokens · History · Settings** (en Settings `←` `→` cambian el valor) |
| `1` `2` `3` `4` | ir directamente a una pestaña |
| `[` `]` | History: rango de tiempo más corto / más largo |
| `↑` `↓` / `j` `k`, `pgup` `pgdn`, `home` `end` | desplazar (Usage, Tokens, History) · mover la selección (Settings) |
| `space` / `enter` | activar o cambiar el ajuste seleccionado (también `←` `→`) |
| `r` | refrescar todo ahora |
| `u` | instalar la versión nueva (solo si hay una) |
| `v` | alternar entre *usado* y *restante* |
| `q` / `ctrl+c` | salir |
| **ratón** | clic en las pestañas, `⇅ used`, `⟳ refresh` y en cualquier ajuste; la rueda desplaza |

Con el ratón capturado, mantén **Shift** para seleccionar texto con el terminal.

### Tokens y pronóstico

La pestaña **Tokens** mantiene limpia la principal y responde a dos preguntas por herramienta.

![vista de tokens de limitly](docs/tokens.png)

- **¿Cuándo se acaba este límite?** Bajo cada límite, una línea dice hacia dónde va al ritmo actual: `on track for 74% at reset` o `⚠ limit in ~8h 43m (22:43) · 2d 20h before reset`. La estimación extrapola el porcentaje que informa la propia herramienta (a partir de las lecturas que limitly guarda, ver History), no los tokens: los límites ponderan modelos, caché y horas punta de forma que nadie ve desde fuera, así que solo el porcentaje del proveedor es "lo que se acaba". Dice `collecting data` hasta tener datos suficientes, nunca hace cuenta atrás con una lectura vieja y no cambia de veredicto por ruido de redondeo.
- **¿Cuántos tokens en esta ventana?** Cada límite muestra los tokens gastados desde que empezó su ventana (un límite por modelo cuenta solo ese modelo); la barra los reparte entre lo que enviaste (normal) y lo que volvió (gris).
- **¿Cuántos tokens en total?** Hoy, últimas 5 horas, 7 y 30 días, una minigráfica de 24 horas, el reparto por modelo y las lecturas de caché aparte. Tokens *nuevos* = entrada fresca + escrituras de caché + salida; las lecturas de caché van aparte porque taparían todo lo demás.

### History

La pestaña **History** dibuja lo que limitly ha registrado, con el mismo estilo monocromo. Elige el rango con `[` `]` o con clic: 24 h, 7 d, 30 d o 90 d.

![vista de historial de limitly](docs/history.png)

Cada herramienta tiene un gráfico de columnas con los tokens que usó: 24 columnas de una hora en 24 h, 7 de un día en 7 d, 10 tramos de 3 días en 30 d y 13 semanas en 90 d, con el periodo actual al final. El título da el total y la columna más alta.

### Ajustes

![ajustes de limitly](docs/settings.png)

Los ajustes se guardan en el mismo instante en que los cambias (verás `✓ saved`) en `%APPDATA%\limitly\config.json`, así que cerrar el terminal nunca pierde nada: intervalo de refresco, usado/restante, formato de la hora de reset (relativa/absoluta/ambas) y, por herramienta, si se muestra, la etiqueta del plan, los temporizadores y cada límite por separado. También puedes tener varios paneles abiertos: cada cambio se fusiona con lo que guardaron los demás y los paneles abiertos recogen los cambios de los otros en un par de segundos.

La interfaz es monocroma (el color de texto de tu terminal, grises, negrita y texto resaltado): el único color es el de cada proveedor, en su recuadro y su nombre. Un límite que se acaba pasa a negrita desde el 60 % y a resaltado desde el 85 %, en vez de ponerse rojo.

## Actualizaciones

limitly busca una versión nueva como mucho cada 12 horas. **Settings → Updates → Install updates** elige qué ocurre:

| Modo | Qué hace |
|---|---|
| `automatic` (por defecto) | descarga la release, verifica su SHA-256 con `checksums.txt`, comprueba que el programa nuevo responde a `--version` y lo sustituye. Los paneles abiertos siguen con la versión vieja hasta que los reinicies; la cabecera muestra `↻ restart`. |
| `notify only` | muestra `↑ v0.6.0` en la cabecera; pulsa `u` (o haz clic) para instalar. |
| `off` | no busca nunca. |

`LIMITLY_NO_UPDATE_CHECK=1` también desactiva las comprobaciones automáticas. Las compilaciones de desarrollo y las copias instaladas con `go install` o con un gestor de paquetes nunca se sustituyen: solo avisan. También puedes hacerlo a mano: `limitly update`, `limitly update --check` (sale con 10 si hay novedades) o `limitly update --version v0.4.0` para volver atrás. El programa viejo queda como `limitly.exe.old` hasta el siguiente arranque, porque Windows no puede borrar un programa en ejecución.

## Cómo obtiene los datos

No hace scraping ni toca tus tokens: le pregunta a la propia CLI de cada herramienta, que se autentica sola.

- **Claude Code**: `claude -p "/usage"` (comando local: sin llamada al modelo, sin gastar tokens, sin guardar sesión) y `claude auth status` una vez para el nombre del plan.
- **Codex**: `codex app-server` (JSON-RPC `account/rateLimits/read`); si falla, la última lectura de límites que Codex dejó en `~/.codex/sessions`.
- **Antigravity**: `agy -p /usage --output-format json`.
- **Grok**: `grok usage --json`.
- **GitHub Copilot**: su CLI no tiene un comando de una sola llamada para el plan (`-p "/usage"` se manda al modelo y gasta cuota), así que `limitly` arranca el servidor JSON-RPC de la propia CLI (`copilot --headless --stdio`, la interfaz que usa el SDK de Copilot) con un `COPILOT_HOME` privado, pide la cuota de la cuenta y lo cierra. No se abre ninguna terminal ni ventana, no se envía ningún prompt ni se llama a ningún modelo, y tus sesiones, historial y logs propios de Copilot no se tocan. Solo se copian los nombres de usuario, nunca una credencial (el token sigue en el almacén de credenciales del sistema). La cifra es de toda la cuenta, así que incluye Visual Studio Code. Funciona en todas las plataformas y se consulta como mucho cada 10 minutos.

### Tokens e historial: qué se lee y qué se guarda

Los tokens salen de los registros que cada herramienta ya guarda en tu ordenador: `~/.claude/projects` (Claude Code), `~/.codex/sessions` (Codex), `~/.copilot/session-state` (Copilot), `~/.grok/agent-host/sessions` (Grok) y `~/.gemini/antigravity-cli/brain` (Antigravity). limitly lee **solo contadores, el nombre del modelo y la hora** de cada petición: nunca un prompt, una respuesta, un nombre de archivo ni una ruta de proyecto. Esos campos ni se copian, así que no hay nada de eso que pueda filtrarse. Lo que guarda, en `%LOCALAPPDATA%\limitly\data`: el porcentaje y la hora de reset de cada lectura (`history\`) y totales de tokens por hora y modelo (`tokens\`). No se envía a ningún sitio. Sigue funcionando aunque una herramienta borre después sus registros, porque los totales se conservan; la retención que elijas en Settings → Data vale para ambos. Se apaga con *Record usage history* y *Count tokens from local logs*, o se borra con *Forget recorded data*. Los registros comprimidos de Codex (`.zst`) no se leen.

Para los números de uso: solo guarda los resultantes en `%LOCALAPPDATA%\limitly`. No envía telemetría. Las únicas peticiones de red propias van a GitHub: comprobar si hay una release nueva como mucho cada 12 horas (una petición HEAD, que muestra a GitHub tu IP y la versión de limitly) y, si las actualizaciones son automáticas o las pides, descargar esa release; se desactivan en Settings → Updates o con `LIMITLY_NO_UPDATE_CHECK=1`. Los procesos hijos van ocultos, con prioridad baja, con timeout y se matan en árbol si se cuelgan. Si una CLI cambia su salida, el panel mantiene el último dato bueno con un aviso. `limitly doctor` enseña qué devolvió cada fuente.

## Comandos

```text
limitly                  abre el panel
limitly --json           datos frescos en JSON (con --cached: solo la caché)
limitly --once           resumen de texto de una sola vez
limitly update           instala la release más nueva (--check: solo mirar; --version vX.Y.Z: una concreta)
limitly doctor           qué se detectó, de dónde y cuánto tarda cada fuente
limitly doctor           qué se detectó, de dónde, qué hay guardado y cuánto tardó cada fuente
limitly render --demo    dibuja un fotograma con datos de ejemplo (añade: 100x30, usage|tokens|history|settings, 24h|7d|30d|90d, --color)
```

## Licencia

**Libre y de código abierto.** `limitly` se publica bajo la [licencia MIT](LICENSE): úsalo, cópialo, modifícalo, compártelo e incluso véndelo, manteniendo el aviso de copyright. Las versiones 0.3.0 a 1.0.0 se publicaron con la PolyForm Noncommercial License 1.0.0 y siguen disponibles con ella; la MIT se aplica desde la versión posterior a la 1.0.0 (y a la 0.1.0 y 0.2.0, que siempre fueron MIT).
