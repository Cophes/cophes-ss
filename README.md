# Cophes SS

<img src="assets/terminal.webp" width="100%" alt="Cophes en letras góticas 3D, el link me.cophes.online y una SS corriendo en PowerShell">

Herramienta de screenshare para Minecraft en Windows. Es un solo exe que se abre en el PC del jugador: lee memoria, procesos, disco y registros de Windows sin cambiar nada y entrega un veredicto con la hora y la ruta de cada rastro.

## Uso

En PowerShell, en el PC del jugador:

```powershell
irm https://ss.xkeern.space | iex
```

El exe también está en [Releases](https://github.com/Cophes/cophes-ss/releases/latest). Al abrirse muestra qué va a revisar: Enter acepta y N cancela.

| Tecla | Acción |
| --- | --- |
| ↑ ↓ | Moverse por los hallazgos |
| Enter / Esc | Abrir y cerrar el detalle |
| Tab | Hallazgos, archivos, línea de tiempo y datos |
| E | Guardar el informe en texto |
| Q | Salir |

Una SS guardada se vuelve a abrir sin repetir la revisión:

```powershell
.\ss-recolector.exe -abrir .\SS-2026-12-16_180000.json.gz
```

## Ghost clients

Un ghost client está hecho para pasar una SS revisada a mano: no tiene menú visible, no deja archivos en la carpeta del juego y borra lo que puede antes de que entre el staff. Cada tipo se esconde distinto y deja rastros distintos.

| Tipo | Cómo se esconde | Dónde lo busca |
| --- | --- | --- |
| Inyectado con cargador | Un exe aparte escribe el cliente en la memoria de `javaw.exe` y lo arranca en un hilo propio. No hay jar: el código vive en memoria privada sin archivo detrás. El cargador cambia de nombre en cada descarga y se queda conectado al juego por una named pipe. | Hilos que arrancan fuera de todo módulo, cabeceras PE en memoria privada, procesos con permiso de escritura sobre el juego, named pipes abiertas, firma Authenticode del exe y carpetas que abrió al arrancar (Prefetch). |
| Agente de Java | Entra con `-javaagent` o por la Attach API con el juego abierto y el jar se borra a los pocos segundos. | Línea de comandos, rutas de jars en memoria que ya no existen, borrados del diario USN con el juego abierto. |
| Mod escondido | Un mod que se saca de `mods`, se renombra o se mueve a otra carpeta antes de la SS. | Logs del juego, clases y `fabric.mod.json` de cada jar del disco, renombrados y movidos del diario USN. |
| Externo | Autoclicker o macro que no toca el juego. | Filtros y drivers de teclado y mouse, ventanas excluidas de la captura, Prefetch y BAM. |
| Limpieza | Borrar el diario USN o los registros de eventos, apagar servicios que guardan historial, cambiar la hora. | Eventos de Windows, servicios reiniciados después del arranque, historial de PowerShell. |

## Cómo funciona

El recolector recorre catorce secciones. Empieza por lo que se pierde al cerrar un programa (procesos, memoria del juego, DNS, named pipes) y sigue con lo que queda en disco y en el registro. Todo se guarda en un `SS-<fecha>.json.gz` en el mismo PC y se analiza en el momento con reglas generales y con firmas de clientes conocidos.

Cada hallazgo trae nivel, hora, ruta y la fuente de donde salió. Para cada archivo marcado dice si sigue en su sitio y dónde más aparece: copias con el mismo nombre, otras carpetas desde donde se ejecutó y lo que el diario USN registró como renombrado o movido.

<img src="assets/detalle.svg" width="100%" alt="Detalle de un hallazgo: el cargador ya no está en su ruta y hay una copia en Descargas">

Solo lee. No escribe en otros procesos, no instala nada, no toca Defender y no recoge documentos, fotos, chats ni datos del navegador.

## Carpetas

- `recolector/`: el exe, una sección por archivo.
- `recolector/informe/`: veredicto, reglas, línea de tiempo y pantalla.
- `recolector/firmante/`: firmante de un exe a partir de su certificado.
- `recolector/jarinfo/`: lectura de jars y mods sin Java.
- `recolector/minecraftid/`: proceso del juego y su launcher.
- `recolector/minecraftlogs/`: mods de los registros del juego.
- `recolector/ver/`: abre una SS guardada.
- `sondeo/`: script de PowerShell que mide qué fuentes se pueden leer.
