# castui

TUI de envío **Cast, Roku y DLNA** escrita en Go: descubre receptores Cast v2,
Rokus y renderers UPnP AV en la LAN, sirve archivos multimedia locales por
HTTP y los reproduce en Default Media Receiver (`CC1AD845`), Roku Media
Assistant (`782875`) o un renderer `AVTransport`. Incluye pestañas multi-TV,
cola, navegador de archivos, input de URL, selector de dispositivo y mando
remoto independiente. La integración DLNA usa un contrato genérico, pero aún
no ha sido calificada físicamente desde CastUI.

## Requisitos

- Go 1.24 o superior (se compila sin CGO).
- El dispositivo Cast/Roku/DLNA y el equipo en la misma red local. El receptor debe
  poder alcanzar el puerto HTTP efímero que abre castui (si hay firewall,
  permítelo).
- `mDNS` para descubrir Cast (`_googlecast._tcp`) y SSDP para Roku
  (`roku:ecp`) y renderers UPnP (`MediaRenderer:1`). `-d <ip>` resuelve Cast/Roku
  directamente; DLNA requiere SSDP para recuperar los servicios UPnP.
- Opcionales: `ffprobe` (preflight de códecs/duración), `ffmpeg` (miniaturas
  de vídeo al seleccionar archivos; si falta, el vídeo sigue siendo reproducible
  y solo se omite la vista previa) y `yt-dlp` (URLs que no son un medio directo).
- Para Roku, el canal Media Assistant (782875) y "Control by mobile apps →
  Network access" activado (ver la sección Roku).

## Build

```sh
set -eu
commit="$(git rev-parse --verify HEAD)"
version="$(bash packaging/version.sh "$commit")"
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags "-s -w -X main.version=$version -X main.commit=${commit:0:12}" \
  -o bin/castui ./cmd/castui
```

## Distribución y estado de calificación

Los workflows de GitHub Actions están configurados para construir paquetes
`.deb` nativos para Termux (`aarch64`, `arm`, `i686`, `x86_64`) y un paquete
x86_64 de Arch Linux. Los artefactos se descargan desde la ejecución del
workflow durante 30 días; no se publican en un repositorio, AUR ni GitHub
Releases. Consulta
[`docs/DISTRIBUTION.md`](docs/DISTRIBUTION.md) para instalación, dependencias,
arquitecturas y calificación. La matriz de estado del producto está en
[`docs/PRODUCT_DEVELOPMENT_MATRIX.md`](docs/PRODUCT_DEVELOPMENT_MATRIX.md).

La construcción cruzada no equivale a ejecución Android: la calificación en
Termux se realiza por separado mediante un workflow manual de Termux Runtime.
No hay un backend concreto de almacenamiento seguro para credenciales de
pairing en Android: existe un contrato de `crypto.Signer` en la rama de
desarrollo, pero `PlatformBackend` permanece fail-closed. DLNA desde CastUI
sigue pendiente de calificación física.

## Uso

```sh
./bin/castui                                    # picker explícito de dispositivos
./bin/castui -d "receiver-name" video.mp4        # cast directo
./bin/castui -d receiver.example:8009 video.mp4  # IP o host:puerto
./bin/castui -d "receiver-name" --dir ~/Downloads # navegador Files desde una carpeta explícita
./bin/castui --debug -d "receiver" video.mp4     # log en ~/.cache/castui/castui.log
./bin/castui --list-devices                     # lista dispositivos y sale
./bin/castui --version                           # versión y commit
./bin/castui --init-config                       # crea o migra configuración sin descubrir TVs
./bin/castui --terminal-info                     # detección local; no consulta el terminal
```

`-d` acepta nombre exacto (sin distinguir mayúsculas), prefijo único, IP o
`host:puerto`, tanto de Cast, Roku como de renderers DLNA descubiertos.

**Sin `-d` nunca se conecta ni castea automáticamente**: siempre aparece el
picker (con el último dispositivo preseleccionado si sigue en la lista) y hace
falta pulsar Enter. Al elegir un dispositivo sin un archivo para reproducir,
Files abre el directorio de trabajo actual; `--dir` permite elegir otro
directorio inicial. El último directorio guardado no reemplaza el directorio de
trabajo al iniciar.

En el arranque interactivo normal (sin `-d` ni un modo de diagnóstico), el
picker aparece antes de cualquier consulta de red. El descubrimiento se
ejecuta en segundo plano, añade resultados por protocolo conforme llegan y
muestra `▶` para streaming y `↔` para mando; los detalles enumeran los
protocolos. Una observación no encontrada en el último escaneo se marca como
disponibilidad desconocida, no como desconectada. La inspección de dispositivos
no inicia reproducción, conexiones remotas ni pairing.

En el panel de detalle del navegador, seleccionar una foto compatible muestra
una vista previa. Para vídeos, `ffmpeg` opcional extrae un solo fotograma
acotado en memoria; no modifica el archivo ni inicia la reproducción. Las
portadas embebidas de música son una función distinta del reproductor.

Seleccionar un dispositivo Cast establece una conexión de lectura y se une al
Default Media Receiver solo si ya está activo; no inicia una aplicación nueva.
El receiver se inicia cuando el usuario solicita reproducción explícita. Cerrar
una vista de ajustes o mando y cambiar de vista conserva las sesiones. Cerrar
una pestaña con `ctrl+w` o salir de CastUI detiene solo el medio activo que esa
pestaña cargó, según el estado/ownership que informe el transporte, y después
cierra sus recursos. Por ello un medio servido por el HTTP local no se promete
que continúe al salir del proceso.

Al sustituir un archivo local, CastUI prepara una URL independiente para el
nuevo medio sin invalidar el anterior hasta que el receptor acepte la carga.
Un rechazo explícito retira la URL nueva y conserva la anterior; una respuesta
perdida no prueba rechazo, por lo que mantiene el último medio confirmado y el
último intento incierto (más el candidato mientras haya una carga en curso).
Una carga posterior aceptada, un Stop propio reconocido o el cierre del servidor
revocan las capacidades anteriores. Ante nuevos intentos inciertos se conserva
solo el más reciente; no se acumulan archivos ni se afirma conocer cuál
reproduce un receptor que no confirmó. Cada URL da acceso únicamente a su
descriptor seleccionado, incluidas peticiones de rango simultáneas.

Extensiones servidas: `.mp4 .m4v .webm .mkv .mov .ts .mp3 .m4a .aac .flac .wav
.ogg .jpg .jpeg .png .gif .m3u8`.

`--debug` (o `CASTUI_DEBUG=1`) escribe en `~/.cache/castui/castui.log` los
tipos de frames Cast enviados/recibidos (sin JSON bruto), `idleReason`, códigos de error, cada petición
HTTP (método, ruta, estado, bytes, `Range`/`Accept-Ranges`/`Content-Range`) y
las operaciones de cola, probe, resolve y config. La ruta se cambia con
`CASTUI_LOG`. La traza omite URLs de reproducción, títulos y texto literal de ECP en las operaciones revisadas; el archivo se crea y ajusta a modo 0600 en POSIX. Puede conservar información de red/dispositivo y mensajes de diagnóstico: revisa y sanea antes de compartir. Los logs antiguos no se reescriben.

## Teclas

Reproducción:

| Tecla | Acción |
|---|---|
| `espacio` | play/pausa |
| `s` | stop y limpiar el medio (no auto-avanza) |
| `←` / `→` | seek -10 s / +10 s |
| `[` / `]` (o `h`) | seek -60 s / +60 s |
| `↑` / `↓` | volumen ±5 |
| `m` | mute |
| `r` | refrescar estado y volumen |

Cola:

| Tecla | Acción |
|---|---|
| `n` / `p` | siguiente / anterior (sin wrap) |
| `c` | abrir/cerrar panel de cola (solo `c`; `Tab` es para pestañas) |
| `enter` | reproducir el seleccionado |
| `x` / `d` | eliminar el seleccionado (si es el actual, lo detiene) |
| `[` / `]` | mover el seleccionado arriba/abajo sin cambiar el medio actual |
| `h` (panel de cola) | historial por dispositivo · `a` activar o desactivar y borrar |
| `p` (panel de cola) | listas locales · `n` guardar copia · `r` renombrar · `e` editar pistas |
| `n` (panel de cola) | marcar la pista seleccionada como siguiente |
| `r` / `s` (panel de cola) | repetir off/todo/una pista; mezclar pistas siguientes |
| `ctrl+x` (panel de cola) | quitar pistas pendientes; conservar el medio actual si CastUI lo posee |

Pestañas y dispositivo:

| Tecla | Acción |
|---|---|
| `Tab` / `Shift+Tab` | siguiente / anterior pestaña |
| `1`..`9` | saltar a pestaña |
| `t` / `+` / `d` | abrir selector para añadir/enfocar pestaña |
| `ctrl+w` | cerrar pestaña activa |
| `k` | mando físico (Cast y Roku) |
| `g` | mando incrustado en pantalla principal |

Modales:

| Tecla | Acción |
|---|---|
| `l` / `o` | navegador de archivos |
| `u` | input de URL |
| `C` | ajustes completos, incluida la pestaña **Teclas** |
| `?` | ayuda |
| `q` / `ctrl+c` | salir de todo |

En el navegador: el campo de búsqueda está siempre visible y filtra al
momento mientras escribes (sin acentos: «pelicula» encuentra «película»);
cada fila lleva icono por tipo (carpeta, vídeo ▶, audio ♪, imagen ◉,
playlist ☰) y metadatos a la derecha (tamaño · formato) cuando se conocen;
en pantallas anchas (≥100 cols) un pane de detalle muestra tipo, tamaño,
fecha de modificación y ruta completa del elemento seleccionado.
`↑/↓` mover, escribir filtra en vivo (cualquier letra, también `a`,
`o`, `r`…), `enter` abrir carpeta o reproducir archivo, `ctrl+s` añadir
a la cola sin castear, `tab`/`shift+tab` filtro todo/vídeo/audio/imagen,
`ctrl+o` orden nombre/tamaño/fecha, `←`/`backspace` subir de carpeta (o
borrar la búsqueda), `ctrl+r` recargar, `ctrl+t` mostrar/ocultar
archivos no soportados, `ctrl+l` ir a Home (solo Files), `ctrl+b` alternar Files/Library, `esc`
borrar la búsqueda o cerrar. Files muestra el sistema de archivos normal.
`ctrl+a` registra la carpeta seleccionada en Library sin mover ni copiar sus
contenidos. Library muestra solo esas carpetas: `ctrl+e` cambia el nombre,
`ctrl+x` quita el registro sin borrar archivos, y `[`/`]` cambia el orden.
Cada pestaña conserva por separado la ubicación y selección de Files y Library;
las definiciones de Library se comparten y persisten en la configuración.
Playlists e historial todavía no están implementados.
Los archivos no soportados se ocultan por defecto (se anuncian en la
línea de filtro). Ratón: clic selecciona, segundo clic abre/reproduce.
La barra de progreso de la pantalla principal también acepta clic para
saltar a esa posición.

El arte local usa primero una imagen sidecar y, si falta, intenta extraer una
portada embebida de MP3 (ID3 APIC), FLAC (PICTURE) o MP4/M4A (covr). Los
metadatos y bytes de imagen están limitados; no se descarga arte externo.
Kitty, SIXEL y Unicode siguen siendo opciones, con Unicode como fallback cuando
no hay un protocolo gráfico utilizable. La geometría real de celdas y el
comportamiento en multiplexores aún no están calificados.

## Pestañas

Cada pestaña es una TV con su propia sesión, media server, cola y estado de
navegación Files/Library. La barra
superior muestra `1 Receiver A ▶ │ 2 Receiver B ⏸ │ +` con indicador por
estado (▶ reproduciendo/buffering, ⏸ pausado, ● conectada/idle, … conectando,
! error).

- `Tab`/`Shift+Tab` ciclan, `1..9` saltan, `t`/`+`/`d` abren el selector
  (añade una pestaña nueva o enfoca la ya abierta; nunca duplica), `ctrl+w`
  cierra la activa.
- La reproducción y el auto-avance siguen en pestañas de fondo.
- Al cerrar la última pestaña se vuelve al picker, sin conectar.
- `q` sale de todo. Al salir solo se detiene el medio que **castui cargó** en
  cada pestaña; una pestaña Roku que solo refleja una reproducción externa no
  recibe Home/Stop.

## Mando Roku ECP (dentro del mando físico)

El mando físico es compartido; el D-pad ECP solo está activo en Roku. En Cast
los botones ECP se muestran atenuados y se informa del motivo al pulsar.
`p` en Cast es “anterior” de la cola; título del botón Play/Pause: espacio.

| Tecla | ECP |
|---|---|
| `↑ ↓ ← →` | Up / Down / Left / Right |
| `enter` | Select |
| `backspace` | Back |
| `h` | Home |
| `p` | Play (toggle en Media Assistant) |
| `f` / `r` | Fwd / Rev |
| `+` / `-` | VolumeUp / VolumeDown |
| `m` | VolumeMute |
| `i` | Info |
| `esc` | cerrar sin enviar |

El cliente Roku solo acepta esa allowlist exacta (cualquier otra tecla se
rechaza antes de tocar HTTP).


## Mando físico (rediseño)

En el mando, `ctrl+d` cancela o desconecta solo el transporte actual.
`ctrl+r` reintenta y `v` permite elegir transporte. Salir del panel conserva
las sesiones conectadas. Si falta autorización, pulsa `b` para solicitar
el emparejamiento con el destino verificado. `Esc` cancela la solicitud.
La conexión espera hasta 8 segundos, cada solicitud de emparejamiento
hasta 30 segundos y el formulario hasta dos minutos. No se guardan códigos
en la configuración. El emparejamiento no controla la reproducción.

La pantalla principal usa un layout en dos paneles (≥100 columnas: medio +
rail de dispositivo; 52–99: apilados; <52: compacto) y el mando tiene un
destino independiente de la reproducción Cast, Roku o DLNA:

- `k` abre el mando a pantalla completa; `g` lo incrusta en la pantalla
  principal. Botones: Back/Home/Info (cuando están disponibles), D-pad + OK,
  transporte (|◀◀ ◀◀ ▶❚❚ ▶▶ ▶▶|), stop/volumen/mute/unmute (si el dispositivo
  lo admite), barra de seek clicable, LCD con título/posición/estado y LED.
- Dentro del mando, `d` abre el selector independiente de destino remoto;
  `↑/↓` navega, `enter` abre la sesión y `esc` vuelve. `r` actualiza la lista
  de forma explícita. Navegar no conecta ni envía comandos; abrir una sesión
  no reemplaza la pestaña multimedia, y el destino remoto explícito se conserva
  al cambiar de pestaña. Funciona incluso sin una pestaña de reproducción.
- Foco: `Tab`/`Shift+Tab` (salta botones deshabilitados), `Enter`/`Espacio`
  pulsan, clic de ratón en botones o en la barra de seek. En Cast el D-pad
  se dibuja atenuado y pulsar un botón no soportado explica el motivo en
  vez de fingir éxito; `←/→` hacen seek ±10 s y `↑/↓` volumen (igual que en
  la pantalla principal). En Roku `←↑↓→` es el D-pad ECP, `p` Play,
  `f`/`r` Fwd/Rev, `+`/`-` volumen, `m` mute, `i` Info, `h` Home.
- Transporte real: play/pausa, seek ±10/±60 (`[`/`]`), volumen y mute por la
  sesión compartida; en Roku el seek usa su ruta aproximada `Fwd`/`Rev`
  (±10 s por pulsación, con salto a keyframe) y el volumen es relativo por
  paso. `stop`/cierre de pestaña/`q` solo detienen medio cargado por castui
  (regla de propiedad existente), nunca una reproducción externa.

#### Teclas editables y nombres visibles

Las teclas de acciones remotas (`h`, `p`, `f`, `r`, `+`, `-`, `m`, `i`, `n`,
`s`) son valores iniciales editables en `C` → **Teclas**; el panel impide
reasignarlas a teclas reservadas para navegación/modos del mando. D-pad, foco y
clic mantienen su comportamiento accesible. Las ayudas del mando solo muestran
acciones admitidas por las capacidades vivas del dispositivo seleccionado.

Los textos de los botones se pueden personalizar (sin cambiar su comando) en
`remote_layouts` dentro de `state.json`. Usa un protocolo como `roku-ecp` o el
ID físico exacto del dispositivo; el override por dispositivo tiene precedencia
y solo se aceptan IDs de botones integrados:

```json
{
  "remote_layouts": {
    "roku-ecp": {"home": "Inicio", "up": "Norte"},
    "device-id-from-CastUI": {"volplus": "Subir"}
  }
}
```

IDs integrados: `back`, `home`, `info`, `up`, `left`, `ok`, `right`, `down`,
`prev`, `rew`, `playpause`, `ff`, `next`, `stop`, `volminus`, `mute`,
`volplus` y `unmute`.

Un nombre visible no añade una acción ni evita la comprobación de capacidades:
los controles no soportados siguen deshabilitados y explican el motivo.

Capturas de verificación (generadas con dispositivos simulados, nunca con
receptores reales): `screenshots/shot-*.html` + PNG. Regenerar con
`go run tools/shot.go -kind cast|roku -state playing|remote|picker -w N -h N`.

Benchmarks de render (`go test ./internal/tui -run XXX -bench .`): vista
principal ≈0,36 ms/op, mando ≈0,28 ms/op, cuerpo del mando ≈0,10 ms/op
(200 iteraciones, Ryzen 3). El tick de 500 ms reutiliza `Snapshot()` local;
el refresco de red sigue siendo cada 5 s por pestaña.


## Refinamiento de interacción (rama refine/remote-interaction)

- Hit-testing por modelo: `computeRemoteLayout` es la única fuente de
  geometría (botones y seek). Cada `View()` construye una layout local,
  la coloca (`placeAt`) en el origen real del shell —fullscreen `k` en
  (0,3), incrustado `g` bajo los paneles— y la publica en
  `atomic.Pointer` del modelo. Ya no hay estado global `lastRemoteHits`;
  redimensionar invalida la layout hasta el siguiente render.
- Seek exacto: el porcentaje se calcula sobre los extremos reales de la
  barra dibujada (`seekPercent`: primer celda=0%, última=100%); clics
  fuera de la barra no buscan. La misma fórmula genera el ancho en
  `seekLine` para cualquier longitud de tiempos.
- Capacidades honestas (`Capabilities`/`buttonEnabled`): volumen/mute
  deshabilitados sin controlador absoluto ni relativo; stop deshabilitado
  salvo medio cargado por castui; prev/next según posición en la cola;
  D-pad ECP solo Roku. Un botón deshabilitado nunca parpadea como pulsado:
  muestra el motivo en el aviso.
- Consistencia render/hit: `remoteBodyWith` dibuja desde las celdas de
  `computeRemoteLayout` (mismos anchos, offsets y huecos del D-pad,
  mismas constantes `bodyY*` y mismo span de seek medido en celdas); no
  hay fórmulas paralelas. Tests (`remote_geometry_test.go`) verifican
  que cada cara renderizada cae dentro de su región de clic en Unicode
  y ASCII, fullscreen e inline, a varios tamaños.
- ASCII explícito: `CASTUI_ASCII=1` (o `TERM=dumb`/sin `utf`) activa un
  juego de glifos ASCII (`borderFor`/glyphSet) independiente del color;
  `NO_COLOR` sigue gestionado por lipgloss/termenv. Forzar unicode con
  `CASTUI_ASCII=0`. El modo se congela al construir el modelo.
- Tests: clics en ambos modos, mapeo de seek 0/mitad/fin/fuera, resize,
  layouts independientes concurrentes (`-race`), volumen sin capacidad,
  propiedad de stop, cola vacía, ASCII/Unicode. Capturas en
  `screenshots/shot-*.html` (CASTUI_ASCII para la variante ASCII).

## Arquitectura de la interfaz

Bubble Tea v1 + Lip Gloss (se mantiene: render diferencial, entrada y
redimensionado ya probados, coste de migración de tview sin beneficio para
una pantalla con dos paneles + un control). Adaptadores por proveedor en
`internal/tui/remote.go` (`dispatchRemote`) sobre las interfaces existentes
`Session`, `VolumeController`, `RelativeVolume` y `RemoteController`;
capacidades en `capabilitiesFor`.

## Roku

Se habla ECP (HTTP, puerto 8060) y la reproducción va por el canal open source
**Media Assistant (782875)**:

1. Instálalo en la Roku (búsqueda "Media Assistant" o
   `https://my.roku.com/add/782875`).
2. En la TV: Ajustes → Sistema → Advanced system settings → Control by mobile
   apps → **Network access: Enabled**.

El envío es `POST /launch/782875?u=<url>&t=v&videoFormat=mp4&videoName=<título>`
(o `/input/782875` si el canal ya está activo). Si la Roku anuncia
`has-play-on-roku=true` se usa el fallback legacy `/input/15985`. Sin Media
Assistant ni legacy se muestra un error con instrucciones y **no se envía
ningún POST**.

Qué funciona: descubrimiento SSDP, play/pausa, stop, cola, auto-avance en fin
limpio, seek por pulsaciones (`Fwd`/`Rev`, nunca `Left`/`Right`, con `Play`
final si estaba reproduciendo), volumen relativo (↑/↓ y mute), mando ECP
y posición/duración reales desde `/query/media-player` (milisegundos; se
extrapola entre polls de 1 s solo si está en PLAYING). `videoFormat` se deduce
de la extensión (mp4/mkv/webm/hls…) y `u` va url-encoded con `url.Values`.

**Fin natural**: Media Assistant no pasa a `close`/`stop` al terminar; se queda
en `state="play"` con la posición en (o unos ms más allá de) la duración. La
sesión lo detecta con dos polls consecutivos en `play` con
`position + 200 ms >= duration` (con latch para no repetir el evento y con la
duración de fin guardada aparte, así otro `mp.Duration` no la corrompe), emite un
único `EventFinished` y ahí sí auto-avanza la cola. El latch solo se libera con
un retroceso claro de posición (nueva reproducción/rebobinado real; margen de
1 s, o medio clip si dura ≤1 s) o al salir por `close`/`stop`/error/`Load`. Un
`stop` de ECP, la app cerrada o un error siguen siendo `CANCELLED`/`ERROR`.

**Sondeo**: cada pestaña Roku abierta consulta `GET /query/media-player` una vez
por segundo siempre (también en idle y tras el fin natural), para notar una
reproducción externa que empiece después, liberar el latch al empezar otra
reproducción y recuperarse de una desconexión.

**Límite del seek Roku**: `Fwd`/`Rev` se resuelven en la Roku por su reproductor
nativo; el salto cae en un keyframe cercano (aprox. ±10 s según el GOP del
archivo), no siempre exactamente 10 s. `Play` reanuda tras el seek.

Una pestaña Roku conectada a una reproducción externa (por ejemplo la película
del usuario en Media Assistant) refleja y puede controlar ese medio
(play/pausa/seek/volumen/mando), pero `s`, `ctrl+w` y `q` **no envían Home** si
castui no cargó ese medio: el stop se decide con `mediaURL != ""`, estado
activo y propiedad del backend (`OwnsPlayback`). Si la TV cambia a contenido
externo (otro plugin o una duración que no puede ser la nuestra) se suelta la
propiedad y el auto-avance de la cola no se dispara para ese medio.

Límites: sin subtítulos, sin transcode, sin posición exacta entre polls, un GET
ECP por segundo y pestaña Roku abierta, sin
soporte de Web Video Caster (WVC), PlayOnRoku legacy solo como fallback.
`has-play-on-roku` depende del modelo.

## Descubrimiento

Cast por mDNS `_googlecast._tcp` (browse de 5 s) y Roku por SSDP M-SEARCH
`ST: roku:ecp` (3 s) + consulta ECP de cada IP, en paralelo. `--list-devices`
imprime `[cast]`/`[roku]` con el hint de cada dispositivo y no castea.

**Fallback Roku sin SSDP**: una Roku en reposo puede dejar de contestar
multicast. En ese caso se barre la `/24` de cada interfaz IPv4 local (`.1-.254`,
sin la IP propia) con `GET /query/device-info` a `:8060` (timeout ~300 ms por
host, pool de 64, ≤2 s en total) y se aceptan solo respuestas 200 con XML de
device-info Roku identificable; luego se identifica igual que por SSDP. El
barrido corre en paralelo con SSDP y añade como mucho ~1 s al descubrimiento;
requiere que la TV esté en la misma subred (`/24`). Si está en otra subred/VLAN,
usa `-d <ip>`. Dedupe por host entre SSDP y barrido.

## URLs y yt-dlp

- Si la URL tiene una extensión de medio conocida (ignorando query/fragment) se
  carga directamente con su MIME y título = basename.
- Si no, se ejecuta `yt-dlp --no-playlist --no-warnings -f
  "b[ext=mp4][acodec!=none][vcodec!=none]/b" --print title --print urls <url>`
  (timeout 25 s, sin shell) y se usa la primera URL http(s). Si yt-dlp no está o
  falla, el error se muestra en la TUI sin cerrarla. No se descarga el vídeo.

## Estado persistido

`$XDG_CONFIG_HOME/castui/state.json` (por defecto
`~/.config/castui/state.json`), con escritura atómica tmp+rename, directorio
`0700` y fichero `0600`:

```json
{"last_device": "CastTestReceiver", "last_host": "receiver.example", "last_dir": "/path/to/videos"}
```

En **c → p**, guarda explícitamente las rutas absolutas de archivos locales
en la configuración. Las URLs se omiten. Usa las flechas para seleccionar,
`[` y `]` para ordenar y `x` para quitar una lista o una referencia sin
borrar archivos. Pulsa `Esc` para volver. `Enter` sustituye la cola inactiva
con los archivos disponibles y muestra el número de ausentes. Si faltan
todos o hay reproducción activa se conserva la cola. Para reproducir,
pulsa `Enter` de nuevo en la cola.

Un JSON corrupto se conserva. La cola activa y el medio actual no se persisten.

### Historial local opcional

En **c → h**, pulsa `a` para activar el historial del dispositivo con
identidad persistente. Se guardan hasta 20 rutas locales absolutas distintas
y sus tiempos en el JSON privado de configuración (sin cifrar, modo 0600).
No se guardan URLs, títulos externos ni credenciales en el historial.
La posición se actualiza aproximadamente cada 10 segundos durante la
reproducción propia o en pausa, salvo mientras consultas el historial.
Usa `x` para quitar una entrada, `X` para vaciar o `a` para desactivar y borrar.
Estas acciones conservan los archivos originales.

Elige con las flechas. `Enter` solicita reanudar y `r` reinicia desde cero.
Ambas acciones sustituyen la cola de esa pestaña al cargar el archivo con
éxito. Abrir el historial no inicia la reproducción. Si falta el archivo,
restáuralo en su ruta o quita la referencia. Si el tiempo no es válido o el
transporte no permite búsqueda segura, usa `r`. Roku admite solo reinicio.
Cast y DLNA comprueban la sesión y la capacidad de búsqueda después de la
carga solicitada. Si falla esa comprobación, el archivo puede seguir desde
el inicio y se muestra un aviso. No se reintenta la búsqueda.

## Preflight

`ffprobe` (si existe) inspecciona el archivo al reproducirlo y muestra en la
tarjeta algo como `H.264 · AAC · 1920×1036 · 01:06`, con aviso amarillo si el
vídeo no es H.264/H.265 o el audio no es AAC/MP3/Opus. Su duración se usa como
inicial hasta que el receptor reporta la suya. Si ffprobe falta o falla, no se
muestra error.

## Estado

Ronda 1: reproducción de un archivo local, picker, controles básicos y log.
Ronda 2: cola con auto-avance solo en fin limpio, navegador de archivos, input
de URL con yt-dlp, selector de dispositivo, persistencia y preflight ffprobe.
Ronda 3: soporte Roku por ECP + Media Assistant, `internal/device` unificado,
`--list-devices`, posición/duración reales de ECP y seek `Fwd`/`Rev`.
Ronda 4: pestañas multi-TV con sesión/cola/server por pestaña, auto-avance en
segundo plano, selector que añade pestañas y mando remoto Roku con allowlist.

Pendiente (rondas siguientes): transcode en vivo, subtítulos, resume de
posición, descarga con yt-dlp, skip-ad y receptor propio. DLNA está implementado;
su calificación física con CastUI sigue pendiente. Consulta
[`docs/ADAPTERS.md`](docs/ADAPTERS.md) para el estado de los transportes.

## Licencia

MIT. Ver `LICENSE` y `NOTICE` (atribución a
[movcaster](https://github.com/juliocesar/movcaster) por la base del protocolo
Cast v2).
