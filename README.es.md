# Limitly

> **know your limits**

**Un solo panel de terminal con los límites de uso de tus CLIs de IA** — Claude Code, Codex, Antigravity, Grok y GitHub Copilot — con porcentajes y tiempos de reset en vivo, detectados automáticamente en tu equipo.

[English](README.md)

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

También: `go install github.com/MarkDev82/limitly/cmd/limitly@latest`, o descargar el archivo de tu plataforma desde [Releases](https://github.com/MarkDev82/limitly/releases).

> macOS y Linux: el código es multiplataforma y las releases incluyen binarios para ambos, pero de momento solo Windows está probado y tiene instalador.

## Uso

| | |
|---|---|
| `tab` / `shift+tab`, `←` `→` | cambiar entre **Usage** y **Settings** |
| `↑` `↓` / `j` `k`, `pgup` `pgdn`, `home` `end` | desplazar (Usage) · mover la selección (Settings) |
| `space` / `enter` | activar o cambiar el ajuste seleccionado (también `←` `→`) |
| `r` | refrescar todo ahora |
| `u` | instalar la versión nueva (solo si hay una) |
| `v` | alternar entre *usado* y *restante* |
| `q` / `ctrl+c` | salir |
| **ratón** | clic en las pestañas, `⇅ used`, `⟳ refresh` y en cualquier ajuste; la rueda desplaza |

Con el ratón capturado, mantén **Shift** para seleccionar texto con el terminal.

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
- **GitHub Copilot**: su CLI no tiene un comando para el plan (`-p "/usage"` se manda al modelo y ACP solo informa de la sesión), así que `limitly` lanza Copilot CLI en un terminal oculto con un `COPILOT_HOME` privado (tus sesiones, historial y logs de Copilot no se tocan), teclea `/usage` y lee la pantalla. Solo se copian los nombres de usuario, nunca una credencial. La cifra es de toda la cuenta, así que incluye Visual Studio Code. Por ahora solo en Windows y como mucho cada 10 minutos.

Solo guarda los números resultantes en `%LOCALAPPDATA%\limitly`. No envía telemetría. Las únicas peticiones de red propias van a GitHub: comprobar si hay una release nueva como mucho cada 12 horas (una petición HEAD, que muestra a GitHub tu IP y la versión de limitly) y, si las actualizaciones son automáticas o las pides, descargar esa release; se desactivan en Settings → Updates o con `LIMITLY_NO_UPDATE_CHECK=1`. Los procesos hijos van ocultos, con prioridad baja, con timeout y se matan en árbol si se cuelgan. Si una CLI cambia su salida, el panel mantiene el último dato bueno con un aviso. `limitly doctor` enseña qué devolvió cada fuente.

## Comandos

```text
limitly                  abre el panel
limitly --json           datos frescos en JSON (con --cached: solo la caché)
limitly --once           resumen de texto de una sola vez
limitly update           instala la release más nueva (--check: solo mirar; --version vX.Y.Z: una concreta)
limitly doctor           qué se detectó, de dónde y cuánto tarda cada fuente
limitly render --demo    dibuja un fotograma con datos de ejemplo
```

## Licencia

**Uso libre, no para lucrarse.** `limitly` se publica bajo la [PolyForm Noncommercial License 1.0.0](LICENSE): puedes usarlo, copiarlo, modificarlo y compartirlo para cualquier fin no comercial (uso personal, estudio, proyectos por afición, entidades sin ánimo de lucro, centros educativos, investigación, instituciones públicas), pero no para sacar beneficio de él. Es una licencia de código disponible, no "open source" en el sentido de la OSI. Las versiones 0.1.0 y 0.2.0 se publicaron antes con licencia MIT y siguen disponibles con ella.
