# Cophes SS

<img src="assets/terminal.webp" width="100%" alt="Cophes en letras góticas 3D, el link me.cophes.online y una SS corriendo en PowerShell">

Herramienta de screenshare para Minecraft Java en Windows y Linux. Revisa el juego en el PC del jugador. Muestra los hallazgos con su fuente, la hora y la ruta cuando están disponibles.

## Uso

En Windows abre PowerShell y ejecuta

```powershell
irm https://ss.xkeern.space | iex
```

En Linux x86_64 o ARM64 abre una terminal en una carpeta privada de tu usuario y ejecuta sin sudo

```bash
curl -fsSL https://ss.xkeern.space/linux | bash
```

Los ejecutables también están en [Releases](https://github.com/Cophes/cophes-ss/releases/latest). Deja Minecraft abierto durante la revisión. Pulsa Enter para empezar o escribe N y pulsa Enter para cancelar. Con R y Enter también se guarda el registro técnico.

| Tecla | Acción |
| --- | --- |
| ↑ ↓ | Moverse por los hallazgos |
| Enter / Esc | Abrir y cerrar el detalle |
| Tab | Hallazgos, archivos, línea de tiempo y datos |
| E | Guardar el informe en texto |
| Q | Salir |

Puedes volver a abrir el informe guardado desde el ejecutable de tu sistema.

```powershell
.\ss-recolector.exe -abrir .\SS-2026-12-22_180000.json.gz
```

```bash
./ss-linux-amd64 -abrir SS-2026-12-22_180000.json.gz
```

### Registro técnico

Con R y Enter se crea un archivo adicional `SS-<fecha>.registro.json`. Incluye un número aleatorio de la SS, los clientes y tipos de señal encontrados, identificadores de mods, huellas SHA-256 y características de JAR que sirven para revisar posibles reglas nuevas. Las observaciones aparecen separadas de las señales que conviene revisar.

También puedes extraerlo de una SS guardada con `-abrir` y `-registro`. El registro se queda junto al informe.

## Qué revisa cada sistema

En Linux hay cinco secciones. Reconoce instalaciones del launcher oficial, Prism, Modrinth, Lunar y CurseForge.

| Sección | Qué lee |
| --- | --- |
| JAVAW | Proceso Java de Minecraft del usuario actual, opciones de arranque, agentes y bibliotecas precargadas. |
| JARS | Mods, versiones y los JAR que Minecraft tiene abiertos, también si ya se borraron de la carpeta. Abre los JAR que van dentro de otros. |
| JUEGO | Listas de mods de los registros recientes, vinculadas a la instancia abierta. |
| HISTORIAL | Categoría y hora de comandos de bash, zsh, fish y sudo: borrado de mods o del historial, limpieza del journal, `ptrace_scope` y `LD_PRELOAD`. |
| ENTORNO | Máquina virtual, grabadores abiertos, cámara virtual y ventanas ocultas a la captura en Hyprland, niri y KWin. |

En Windows hay quince secciones. La revisión empieza por los procesos, la memoria de Minecraft, el DNS y los canales abiertos. Después consulta archivos, el diario de cambios de C:, los registros del sistema y si el equipo es una máquina virtual.

## Ghost clients en Windows

Un ghost client está hecho para pasar una SS revisada a mano: no tiene menú visible, no deja archivos en la carpeta del juego y borra lo que puede antes de que entre el staff. Cada tipo se esconde distinto y deja rastros distintos.

| Tipo | Cómo se esconde | Dónde lo busca |
| --- | --- | --- |
| Inyectado con cargador | Un exe aparte escribe el cliente en la memoria de `javaw.exe` y lo arranca en un hilo propio. No hay jar: el código vive en memoria privada sin archivo detrás. El cargador cambia de nombre en cada descarga y se queda conectado al juego por una named pipe. | Hilos que arrancan fuera de todo módulo, cabeceras PE en memoria privada, procesos con permiso de escritura sobre el juego, named pipes abiertas, firma Authenticode del exe y carpetas que abrió al arrancar (Prefetch). |
| Agente de Java | Entra con `-javaagent` o por la Attach API con el juego abierto y el jar se borra a los pocos segundos. | Línea de comandos, rutas de jars en memoria que ya no existen, borrados del diario USN con el juego abierto. |
| Mod escondido | Un mod que se saca de `mods`, se renombra o se mueve a otra carpeta antes de la SS. | Logs del juego, clases y `fabric.mod.json` de cada jar del disco, renombrados y movidos del diario USN. |
| Externo | Autoclicker o macro que no toca el juego. | Filtros y drivers de teclado y mouse, ventanas excluidas de la captura, Prefetch y BAM. |
| Limpieza | Borrar el diario USN o los registros de eventos, apagar servicios que guardan historial, cambiar la hora. | Eventos de Windows, servicios reiniciados después del arranque, historial de PowerShell. |

## Cómo funciona

El análisis se hace en el momento con reglas generales y firmas de clientes conocidos. El informe completo queda en `SS-<fecha>.json.gz`. Al usar los comandos de arriba, Windows lo guarda en la carpeta Cophes-SS del escritorio y Linux en el directorio actual.

En la pantalla de resultados, un clic sobre una ruta la copia y el clic derecho abre su carpeta. El botón de abajo, o la tecla `c`, copia el informe para pegarlo.

Cada hallazgo trae nivel, hora, ruta y la fuente de donde salió. Para cada archivo marcado dice si sigue en su sitio y dónde más aparece: copias con el mismo nombre, otras carpetas desde donde se ejecutó y lo que el diario USN registró como renombrado o movido.

<img src="assets/detalle.svg" width="100%" alt="Detalle de un hallazgo: el cargador ya no está en su ruta y hay una copia en Descargas">

Solo lee. No escribe en otros procesos, no instala nada, no toca Defender y no recoge documentos, fotos, chats ni datos del navegador.

## Carpetas

- `recolector/`: el programa para Windows y Linux.
- `recolector/informe/`: resultados, reglas, línea de tiempo, registro y pantalla.
- `recolector/firmante/`: firmante de un exe a partir de su certificado.
- `recolector/jarinfo/`: lectura de jars y mods sin Java.
- `recolector/minecraftid/`: proceso del juego y su launcher.
- `recolector/minecraftlogs/`: mods de los registros del juego.
- `recolector/ver/`: abre una SS guardada.
- `sondeo/`: script de PowerShell que mide qué fuentes se pueden leer.
