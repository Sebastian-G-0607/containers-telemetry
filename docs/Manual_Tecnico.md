# Manual Técnico del Sistema de Monitoreo y Control de Contenedores

Este documento detalla la arquitectura, el funcionamiento interno, los flujos de ejecución y las especificaciones técnicas del sistema de monitoreo y control de contenedores. Ha sido redactado para que otros desarrolladores puedan comprender, mantener y extender la solución con facilidad.

---

## 1. Arquitectura General del Sistema

El sistema está diseñado bajo una arquitectura híbrida de dos niveles de privilegios (Kernel Space y User Space) para recolectar métricas del sistema operativo a bajo nivel de forma eficiente y aplicar reglas de ciclo de vida en espacio de usuario.

### Componentes del Sistema

1. **Kernel Space (Módulo del Kernel Linux):**
   - Un módulo de kernel escrito en C (`system-processes.c`) que recopila estadísticas en tiempo real directamente de las estructuras internas del kernel (`task_struct`, `sysinfo`, etc.).
   - Expone un archivo virtual en `/proc/continfo_pr1_so1_202300694` que entrega información del host y de los procesos en formato estructurado JSON.

2. **User Space (Daemon de Go):**
   - El daemon de Go (`go-daemon.go`) actúa como el orquestador principal.
   - Realiza la inicialización del entorno (desactivar SELinux temporalmente, levantar Valkey y Grafana vía Docker Compose, configurar el cronjob e instalar el módulo de kernel).
   - Ejecuta un ciclo continuo de monitoreo donde lee la interfaz `/proc`, agrupa procesos por contenedor mediante el análisis de cgroups, almacena las métricas en la base de datos Valkey y aplica una política de eliminación sobre los contenedores que exceden ciertos límites de consumo de recursos.

3. **Cronjob de Carga (Script Bash y Binario de Registro):**
   - Un script de creación de contenedores (`create-five-containers.sh`) programado para ejecutarse cada 2 minutos que lanza 5 contenedores de forma aleatoria con cargas variadas. Todos los contenedores se registran bajo un slice específico de cgroups (`P1Containers.slice`).
   - El instalador del cronjob (`cronjob-go.go`) automatiza su adición en el `crontab` del usuario de manera segura.

4. **Base de Datos y Visualización:**
   - **Valkey:** Una base de datos en memoria (fork de Redis) que almacena el estado activo, los rankings y las series temporales de métricas mediante Redis Streams.
   - **Grafana:** Utiliza el plugin `redis-datasource` para consultar la base de datos Valkey y mostrar tableros dinámicos en tiempo real del uso de CPU, RAM e historial de eliminaciones.

### Diagrama de Arquitectura

```mermaid
graph TD
    subgraph Kernel Space (Kernel de Linux)
        KM[Módulo de Kernel: system-processes.ko] -->|Expone interfaz proc| PF[/proc/continfo_pr1_so1_202300694]
        Kernel[Kernel Task List / struct task_struct] -->|Lectura directa| KM
    end

    subgraph User Space (Espacio de Usuario)
        Daemon[Go Daemon: go-daemon]
        Cron[Servicio Cron] -->|Ejecuta cada 2 min| CronScript[Script: create-five-containers.sh]
        CronScript -->|docker run --cgroup-parent| DockerEngine[Docker Engine]
        
        Daemon -->|1. Lee JSON de estadísticas| PF
        Daemon -->|2. Procesa y agrupa métricas| Daemon
        Daemon -->|3. Escribe métricas, rankings e historial| Valkey[(Base de Datos Valkey)]
        Daemon -->|4. Aplica políticas y destruye excesos| DockerEngine
    end

    subgraph Visualización y Monitoreo
        Grafana[Grafana Dashboard] -->|Consulta periódica| Valkey
    end
```

---

## 2. Flujo de Ejecución y Secuencia

El flujo operacional del sistema se divide en dos fases principales: **Arranque / Inicialización** y el **Ciclo de Monitoreo / Control**.

### Fase de Inicialización (Startup)
Al iniciar el servicio del daemon de Go:
1. **SELinux:** Se ejecuta `setenforce 0` para colocarlo en modo permisivo y asegurar que el daemon pueda leer sin restricciones el archivo virtual de `/proc` y escribir en crontab.
2. **Valkey & Grafana:** Se levantan los servicios de infraestructura mediante Docker Compose (`docker compose up -d`).
3. **Cronjob:** Se ejecuta el binario del cronjob (`cronjob-bin`) que da permisos de ejecución al script de creación de contenedores y lo registra en el crontab del usuario.
4. **Módulo de Kernel:** Compila el módulo (`make`), elimina cualquier versión previa con `rmmod` y lo carga en el kernel con `insmod system-processes.ko`. Finalmente limpia los archivos objeto generados (`make clean`).

### Ciclo de Monitoreo (Main Loop)
Se ejecuta de manera indefinida con un intervalo de espera aleatorio entre **20 y 60 segundos** en cada iteración.

```mermaid
sequenceDiagram
    autonumber
    participant Proc as Interfaz /proc
    participant Daemon as Daemon (Go)
    participant Valkey as Valkey DB
    participant Docker as Docker Engine
    participant Cron as Cron (Script)

    Cron->>Docker: docker run --cgroup-parent=P1Containers.slice (5 contenedores aleatorios)
    Note over Docker: Contenedores corriendo dentro del cgroup /P1Containers.slice/docker-<HASH>.scope

    loop Bucle Principal (Cada 20-60 seg aleatorios)
        Daemon->>Proc: Lee contenido de /proc/continfo_pr1_so1_202300694
        Proc-->>Daemon: Retorna JSON de estadísticas del sistema y procesos
        Daemon->>Daemon: Agrupa procesos y suma métricas por contenedor (cgroup prefix '/P1Containers.slice/docker-')
        
        Daemon->>Valkey: Registra ram:total (si no se ha enviado), ram:free, ram:used (Streams)
        Daemon->>Valkey: Registra containers:active (Set), rankings (CPU/RAM Sorted Sets) y métricas de containers (Streams)
        
        loop Por cada contenedor activo
            Daemon->>Valkey: SADD containers:active <HASH>
            Daemon->>Valkey: SET container:<HASH>:type <TIPO>
            Daemon->>Valkey: ZADD ranking:cpu y ranking:ram (Miembro: PID:HASH, Score: Consumo)
            Daemon->>Valkey: XADD métricas individuales del contenedor (cpu, ram, rss, vsz)
        end
        
        Daemon->>Daemon: Clasifica contenedores en Clases (High: client, sh+sleep2 | Low: sleep240)
        Daemon->>Daemon: Evalúa si superan umbrales y calcula Score ponderado para candidatos a eliminación
        
        alt Contenedor High excede umbral y hay más de 2 contenedores High activos
            Daemon->>Docker: docker rm -f <HASH>
            Daemon->>Valkey: XADD containers:deleted <Metricas del contenedor eliminado>
        else Contenedor Low excede umbral y hay más de 3 contenedores Low activos
            Daemon->>Docker: docker rm -f <HASH>
            Daemon->>Valkey: XADD containers:deleted <Metricas del contenedor eliminado>
        end
    end
```

---

## 3. Descripción de los Componentes

### 3.1. Módulo del Kernel: `system-processes`

Ubicado en el directorio de módulo de kernel (`kernel-module/`). Su propósito es la introspección del estado del sistema operativo directamente en espacio de kernel.

#### Estructura del Código Fuente (`system-processes.c`)
- **`init_system_info` / `exit_system_info`:** Funciones de inicialización y salida del módulo. Utilizan `proc_create` para registrar la entrada en `/proc` y `remove_proc_entry` para eliminarla al descargar el módulo.
- **`render_sysinfo`:** La función crítica que genera el JSON.
  - Utiliza `si_meminfo(&mem_info)` para obtener estadísticas de memoria física en páginas.
  - Calcula la memoria RAM total, libre y usada. La RAM disponible se deduce mediante:
    $$\text{Disponible} = \text{Free} + \text{Cached} + \text{SlabReclaimable} - \text{Buffers}$$
    Y la RAM Usada es la diferencia:
    $$\text{Usada} = \text{Total} - \text{Disponible}$$
  - Recorre la lista de procesos activos usando la macro `for_each_process(tsk)`.
  - Para cada proceso (`task_struct`), calcula:
    - **Uso de Memoria Virtual (vsz) y Física (rss):** Leyendo del descriptor de memoria virtual del proceso `tsk->mm` (`total_vm` y el RSS obtenido vía `get_mm_rss(tsk->mm)`).
    - **Uso de CPU (%):** Obteniendo los ticks acumulados de CPU en espacio de usuario (`utime`) y kernel (`stime`), dividiéndolos por los ticks totales del sistema operativo (`jiffies`) y ponderándolo por el número de procesadores activos (`num_online_cpus()`).
    - **Pertenencia a Contenedores:** Compara `task_active_pid_ns(tsk)->level > 0`. Si el nivel del espacio de nombres de PIDs es mayor a 0, significa que el proceso corre dentro de un contenedor.
    - **Ruta del Cgroup:** Obtiene la ruta del cgroup por defecto asociado al proceso en `tsk->cgroups->dfl_cgrp` usando `cgroup_path`.
    - **Línea de Comandos (`Cmdline`):** Implementada en la función `fetch_task_cmdline`, que lee con cuidado la memoria de usuario del proceso (`arg_start` y `arg_end`) a través de la función `access_process_vm`.

#### Estructura del JSON de Retorno
El archivo `/proc/continfo_pr1_so1_202300694` produce una salida estructurada como sigue:

```json
{
  "Totalram": 16104820,
  "Freeram": 8503920,
  "Usedram": 7600900,
  "Procs": 285,
  "Processes": [
    {
      "PID": 12450,
      "Name": "sleep",
      "Cmdline": "sleep 240",
      "vsz": 1636,
      "rss": 912,
      "Memory_Usage": 0.0056,
      "CPU_Usage": 0.0345,
      "Container": true,
      "Cgroup": "/P1Containers.slice/docker-7a2c81fb87d6...scope"
    }
  ]
}
```

---

### 3.2. Daemon de Go: `go-daemon`

Ubicado en el directorio del daemon (`go-daemon/`). Este componente es el centro neurálgico del monitoreo continuo, agregación de métricas y la toma de decisiones.

#### Agrupación de Procesos por Contenedor
Aunque el módulo de kernel reporta procesos individuales, los contenedores Docker suelen ejecutar más de un proceso (como la shell y el ejecutable principal). El daemon agrupa los datos analizando la propiedad `Cgroup` y `Container`:
1. Verifica que `Container` sea `true`.
2. Valida que el `Cgroup` empiece con `/P1Containers.slice/docker-`.
3. Extrae la subcadena que representa el hash único de 64 caracteres del contenedor Docker.
4. Suma los consumos de todos los procesos asociados a ese hash (`CPUUsage`, `MemoryUsage`, `RSS`, `VSZ`) y cuenta la cantidad de procesos que posee.

#### Clasificación y Umbrales
Los contenedores se clasifican en tres tipos y dos clases:

| Tipo | Comando Detectado | Clase | Umbrales de Consumo |
| :--- | :--- | :---: | :--- |
| **`client`** | `/client` | **High** | CPU: `0.0388%`, RAM: `0.0660%`, RSS: `10584.0 KB`, VSZ: `1606276.0 KB` |
| **`sh+sleep2`** | `sh -c while...` o `sleep 2` | **High** | CPU: `0.1234%`, RAM: `0.0107%`, RSS: `1727.2 KB`, VSZ: `3288.0 KB` |
| **`sleep240`** | `sleep 240` | **Low** | CPU: `0.0345%`, RAM: `0.0056%`, RSS: `912.0 KB`, VSZ: `1636.0 KB` |

#### Algoritmo de Destrucción y Políticas de Evicción
Si un contenedor excede **cualquiera** de sus umbrales definidos en el mapa de umbrales (`ThresholdMap`), es marcado como candidato de eliminación. El proceso es el siguiente:

1. **Cálculo de Score Ponderado:**
   Se calcula un puntaje ponderado utilizando la función `getWeightedScore`:
   $$\text{Score} = 0.40 \times \text{MemoryUsage} + 0.30 \times \text{RSS} + 0.20 \times \text{CPUUsage} + 0.10 \times \text{VSZ}$$
2. **Ordenamiento:**
   Los contenedores candidatos se ordenan de mayor a menor según su `Score`. Esto garantiza que los contenedores más problemáticos se eliminen primero.
3. **Restricciones de Población Mínima:**
   El sistema debe garantizar alta disponibilidad y persistencia mínima de carga de trabajo. Por ello implementa límites estrictos:
   - **Clase High (`client`, `sh+sleep2`):** Se debe mantener al menos **2** contenedores activos en todo momento.
   - **Clase Low (`sleep240`):** Se debe mantener al menos **3** contenedores activos en todo momento.
4. **Eliminación:**
   Se itera la lista ordenada. Si el contenedor pertenece a la clase High y el conteo total actual de contenedores High es superior a 2, se elimina mediante `docker rm -f <HASH>` y se decrementa el contador. Si pertenece a la clase Low y el conteo de Low es superior a 3, se realiza el mismo proceso. En caso contrario, se ignora su eliminación para no vulnerar el mínimo establecido.

---

### 3.3. Estructuras y Registros en Valkey

El daemon interactúa con Valkey utilizando diferentes estructuras de datos Redis optimizadas:

*   **Métricas del Host:**
    *   `ram:total` (String): Almacena la RAM total en KB del host (se escribe solo en la primera iteración exitosa).
    *   `ram:free` y `ram:used` (Streams): Registro histórico de RAM en formato temporal.
*   **Métricas de Contenedores Activos:**
    *   `containers:active` (Set): Contiene la lista de hashes de los contenedores que se encuentran corriendo en la iteración actual. Se limpia y reescribe por completo en cada bucle.
    *   `container:<HASH>:type` (String): Registra el tipo de contenedor (`client`, `sh+sleep2`, `sleep240`) con un tiempo de expiración (TTL) de 1 hora.
    *   `ranking:cpu` y `ranking:ram` (Sorted Sets / ZSET): Almacenan el ranking de contenedores. El *Score* es el porcentaje de uso de CPU o RAM del contenedor y el *Miembro* tiene el formato `PID:HASH` (donde PID es el identificador del proceso principal del contenedor).
    *   `container:<HASH>:cpu`, `container:<HASH>:ram`, `container:<HASH>:rss`, `container:<HASH>:vsz` (Streams): Series temporales individuales para graficar la evolución de cada contenedor activo.
*   **Historial de Eliminaciones:**
    *   `containers:deleted` (Stream): Bitácora de eventos de evicción. Cada entrada contiene el hash, tipo, clase, score ponderado y las métricas detalladas en el momento exacto en que fue forzado a detenerse.

---

### 3.4. Componente Cronjob de Carga

Este módulo simula la carga dinámica de contenedores en el host.

- **Script de creación de contenedores (`create-five-containers.sh`):**
  Asegura la descarga previa de las imágenes (`alpine` y `roldyoran/go-client`). En cada corrida selecciona al azar 5 contenedores basándose en 3 configuraciones posibles.
  **Importante:** Ejecuta los contenedores especificando `--cgroup-parent=P1Containers.slice` para forzar la jerarquía de cgroups en el sistema de archivos de control (`/sys/fs/cgroup/P1Containers.slice/docker-...`).
- **Registro automatizado del cronjob (`cronjob-go.go`):**
  Es un helper utilitario. Obtiene la ruta absoluta del script Bash, le da permisos de ejecución (`0755`) y lo registra de manera segura en crontab usando `crontab -` para que corra cada 2 minutos (`*/2 * * * *`). Evita duplicidades si el script ya se encuentra programado.

---

## 4. Estructura del Proyecto

A continuación se presenta el árbol de archivos y directorios del proyecto, referenciando los elementos por su ubicación y nombre de archivo:

```text
├── 📂 cronjob/                                      # Módulo generador de carga
│   ├── 📄 cronjob-go.go                             # Registro automatizado en crontab
│   ├── 📄 create-five-containers.sh                 # Script bash de instanciación de containers
│   └── 📄 create-five-containers.sh.log             # Archivo de bitácora del cronjob
│
├── 📂 go-daemon/                                    # Orquestador y orquestación de métricas
│   ├── 📄 go-daemon.go                              # Archivo principal de control en Go
│   ├── 📄 go.mod                                    # Definición de módulo Go
│   └── 📄 go.sum                                    # Verificación de sumas de módulos
│
├── 📂 kernel-module/                                # Introspección a nivel de Kernel
│   ├── 📄 system-processes.c                        # Código en C del módulo
│   └── 📄 Makefile                                  # Instrucciones de compilación
│
├── 📂 docs/                                         # Carpeta de documentación técnica
│   ├── 📄 Manual_Tecnico.md                         # Este manual
│   └── 📄 Manual_de_Instalacion_y_Operacion.md      # Manual de instalación y operaciones
│
├── 📄 docker-compose.yaml                           # Infraestructura de Valkey y Grafana
└── 📄 README.md                                     # Breve descripción del laboratorio
```

---

## 5. Dependencias y Requisitos Tecnológicos

Para compilar, ejecutar y mantener el proyecto se requiere el siguiente stack de software:

*   **Sistema Operativo:** GNU/Linux (preferiblemente distribuciones basadas en Debian/Ubuntu con Systemd y kernel moderno versión 5.x o superior).
*   **Compiladores e Instaladores:**
    *   **Go (versión 1.20 o superior):** Necesario para compilar el daemon y el utilitario de registro de cronjob.
    *   **GCC & GNU Make:** Necesarios para compilar el módulo de kernel contra las cabeceras locales.
    *   **Cabeceras del Kernel Linux:** Requerido por el Makefile para construir el archivo `.ko`.
*   **Servicio de Contenedores:**
    *   **Docker Engine:** Para poder instanciar los contenedores y slices.
    *   **Docker Compose V2:** Utilizado para gestionar el despliegue de Valkey y Grafana de forma automatizada.
*   **Utilidades del Sistema:**
    *   **Crontab:** Debe estar instalado y habilitado el daemon `cron` para que los contenedores dinámicos se generen.
    *   **Sudo:** El daemon de Go requiere correr como administrador (usuario `root`) para realizar operaciones de instalación de módulos y manipulación de contenedores.

---

## 6. Mantenimiento y Extensibilidad

### Modificar Umbrales de Recursos
Si se desea ajustar los límites que determinan si un contenedor está excediendo el uso aceptable de recursos, se debe modificar el mapa global `ThresholdMap` en el archivo principal de Go (`go-daemon.go`):

```go
var ThresholdMap = map[string]Thresholds{
	"client": {
		CPU: 0.05,       // Incrementado a 0.05%
		RAM: 0.08,       // Incrementado a 0.08%
		RSS: 12000.0,    // 12 MB
		VSZ: 1800000.0,  // 1.8 GB
	},
    // ...
}
```

### Agregar un Nuevo Tipo de Contenedor
1. Modifique el script de creación de contenedores (`create-five-containers.sh`) agregando el comando correspondiente a la lista de comandos de Docker.
2. Actualice la lógica de identificación en la función `getContainerType` en el daemon de Go para detectar la firma del nuevo comando de ejecución.
3. Defina los límites en el mapa `ThresholdMap` utilizando el nuevo nombre clave asignado en el paso anterior.
