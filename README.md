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

Los ejecutables también están en [Releases](https://github.com/Cophes/cophes-ss/releases/latest). Deja Minecraft abierto. Windows pide permiso de administrador para consultar registros del sistema y el diario de cambios del disco.

- **Enter** inicia la revisión y guarda el informe local.
- **R y Enter** añade el registro técnico.
- **N y Enter** cancela antes de recoger datos.

Si se identifica Minecraft en tu cuenta, aparece otro aviso con los identificadores de proceso (PID). **S y Enter** autoriza la lectura de memoria de esas instancias durante esta revisión. **Enter** la omite y continúa con el resto. Si el sistema impide la lectura, queda indicado en el informe.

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

En ambos sistemas, JARS revisa primero el juego y después busca JAR en las carpetas locales del usuario. En Descargas, Escritorio y temporales del perfil también consulta el índice de los ZIP para localizar clases, mods y JAR internos. La búsqueda adicional muestra cuántas carpetas y archivos revisó y conserva solo los que coinciden con una regla. Omite enlaces, ubicaciones de credenciales y navegadores, carpetas de Git y dependencias de Node. Si llega a un límite o falla una lectura, lo indica en los avisos.

Un mod con extensión `.jar.disabled` que solo aparece en disco se marca como deshabilitado con prioridad MEDIA. El detalle indica por separado si Minecraft tenía el archivo abierto o si el mod figura en un registro de la partida.

En Linux hay seis secciones. Reconoce instalaciones del launcher oficial, Prism, Modrinth, Lunar y CurseForge.

| Sección | Qué lee |
| --- | --- |
| JAVAW | Proceso Java de Minecraft del usuario actual, opciones de arranque, agentes y bibliotecas precargadas. |
| MEMORIA | Bibliotecas y JAR con marca de borrado en el mapa de la JVM. Si Linux permite la lectura, compara indicadores conocidos con páginas privadas residentes del juego. |
| JARS | Mods, versiones y los JAR que Minecraft tiene abiertos, también si ya se borraron de la carpeta. Abre los JAR que van dentro de otros. |
| JUEGO | Listas de mods de los registros recientes, vinculadas a la instancia abierta. |
| HISTORIAL | Categoría y hora de comandos de bash, zsh, fish y sudo: borrado de mods o del historial, limpieza del journal, `ptrace_scope` y `LD_PRELOAD`. |
| ENTORNO | Máquina virtual, grabadores abiertos, cámara virtual y ventanas ocultas a la captura en Hyprland, niri y KWin. |

MEMORIA solo se aplica a instancias de Minecraft confirmadas del usuario actual. El resultado indica cuántos MiB se revisaron y si hubo restricciones de acceso. Se guardan recuentos de coincidencias, sin copiar textos ni generar volcados de memoria. Un texto puede quedar en la JVM después de descargar un mod o aparecer por otros motivos.

En Windows hay quince secciones. Se registran programas y canales abiertos, ventanas excluidas de la captura, nombres de la caché DNS, ejecutables y JAR del perfil y de la raíz de las unidades. También se consultan servicios, eventos, tareas, controladores, categorías del historial de PowerShell, grabadores y máquinas virtuales. Los registros de ejecución y el diario de cambios de C: pueden incluir nombres y rutas de otras cuentas del equipo.

Con el permiso de memoria, Windows revisa módulos, hilos y regiones de Minecraft, rastros de JAR y programas con acceso de escritura al juego. La memoria puede contener datos privados. Se guardan resultados técnicos como rutas, módulos y recuentos, sin guardar conversaciones ni volcados.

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

La revisión es de solo lectura. No instala nada, no modifica Defender ni busca contraseñas, documentos, fotos o conversaciones. El informe incluye el nombre del equipo, rutas y horas. Se queda en el equipo hasta que decidas compartirlo.

## Carpetas

- `recolector/`: el programa para Windows y Linux.
- `recolector/informe/`: resultados, reglas, línea de tiempo, registro y pantalla.
- `recolector/firmante/`: firmante de un exe a partir de su certificado.
- `recolector/jarinfo/`: lectura de jars y mods sin Java.
- `recolector/minecraftid/`: proceso del juego y su launcher.
- `recolector/minecraftlogs/`: mods de los registros del juego.
- `recolector/ver/`: abre una SS guardada.
- `sondeo/`: script de PowerShell que mide qué fuentes se pueden leer.
