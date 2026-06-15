# Manual de Instalación y Operación del Sistema (Fedora / Red Hat)

Este manual está diseñado para administradores del sistema e ingenieros de DevOps. Explica paso a paso cómo instalar, configurar, operar y solucionar problemas del sistema de monitoreo y control de contenedores desde cero, enfocado en **Fedora** y distribuciones basadas en **Red Hat Enterprise Linux (RHEL)**.

---

## 1. Requisitos Previos del Sistema

Antes de iniciar la instalación, asegúrese de cumplir con los siguientes componentes de software y dependencias. Las instrucciones están orientadas a Fedora y RHEL/CentOS Stream (versiones 9 o superiores).

### 1.1. Actualización e Instalación de Herramientas de Compilación
El módulo de kernel requiere compilarse dinámicamente contra el kernel en ejecución. Instale las herramientas de desarrollo y las cabeceras de desarrollo del kernel (`kernel-devel` y `kernel-headers`):

```bash
sudo dnf update -y
sudo dnf groupinstall -y "Development Tools"
sudo dnf install -y kernel-devel-$(uname -r) kernel-headers-$(uname -r) elfutils-libelf-devel
```

### 1.2. Entorno de Ejecución Go
El daemon de Go y el configurador del cronjob están desarrollados en Go. Instale el paquete del compilador oficial:

```bash
sudo dnf install -y golang
```

Verifique la instalación del compilador:
```bash
go version
```

### 1.3. Contenedores y Orquestación (Docker CE)
En Fedora/RHEL, el motor predeterminado suele ser Podman. Sin embargo, dado que el daemon utiliza comandos de Docker y Docker Compose, configuraremos el repositorio oficial de Docker CE.

1. Añada el repositorio de Docker:
   * **En Fedora:**
     ```bash
     sudo dnf install -y dnf-plugins-core
     sudo dnf config-manager --add-repo https://download.docker.com/linux/fedora/docker-ce.repo
     ```
   * **En RHEL / Rocky Linux / AlmaLinux:**
     ```bash
     sudo dnf install -y dnf-plugins-core
     sudo dnf config-manager --add-repo https://download.docker.com/linux/centos/docker-ce.repo
     ```

2. Instale el motor de Docker y el plugin de Docker Compose:
   ```bash
   sudo dnf install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
   ```

3. Inicie y habilite el servicio de Docker:
   ```bash
   sudo systemctl enable --now docker
   ```

### 1.4. Servicio de Cron (Cronie)
Fedora y RHEL utilizan el paquete `cronie` para la programación de tareas. Asegúrese de que esté instalado y activo:

```bash
sudo dnf install -y cronie
sudo systemctl enable --now crond
```

---

## 2. Preparación y Compilación de Componentes

Antes de registrar el daemon como un servicio de Systemd, debemos compilar el código fuente del orquestador y los helpers.

### 2.1. Acceder a la Ruta del Repositorio
Para este manual, asumiremos que el código del proyecto se encuentra en la ruta absoluta del workspace:
`/home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026`

*Si su ruta es distinta, reemplácela correspondientemente en los archivos de configuración.*

### 2.2. Compilación del Registrador de Cronjob
El instalador del cronjob necesita compilarse a un binario llamado `cronjob-bin` dentro de la carpeta `cronjob`:

```bash
cd /home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026/cronjob
go build -o cronjob-bin cronjob-go.go
```

### 2.3. Compilación del Daemon de Go
Compile el código fuente del daemon principal en su respectivo directorio:

```bash
cd /home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026/go-daemon
go build -o go-daemon go-daemon.go
```

---

## 3. Configuración y Registro del Daemon de Go como Servicio (Systemd)

Para garantizar la ejecución continua del daemon en segundo plano y que este se inicie automáticamente tras un reinicio del servidor, lo registraremos bajo `systemd`.

### 3.1. Crear el Archivo de Unidad del Servicio
Cree un archivo de configuración en la ruta `/etc/systemd/system/go-daemon.service` con el siguiente contenido.

> [!IMPORTANT]
> Es crucial configurar el `WorkingDirectory` apuntando a la raíz del repositorio, ya que el daemon utiliza rutas relativas para compilar el módulo del kernel (`kernel-module/`) y ejecutar el cronjob (`cronjob/`).
> Asimismo, debe correr bajo `User=root` debido a que carga módulos del kernel (`insmod`) y ejecuta comandos de docker directos.

Cree el archivo con su editor preferido (por ejemplo, `sudo vi` o `sudo nano`):

```ini
[Unit]
Description=Servicio de Monitoreo de Contenedores y Control de Ciclo de Vida
After=docker.service crond.service
Requires=docker.service

[Service]
Type=simple
User=root
WorkingDirectory=/home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026
ExecStart=/home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026/go-daemon/go-daemon
Restart=always
RestartSec=10
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
```

### 3.2. Registrar y Activar el Servicio
Ejecute los siguientes comandos para recargar el gestor de Systemd, habilitar el servicio y arrancarlo por primera vez:

```bash
# Recargar configuraciones de systemd
sudo systemctl daemon-reload

# Habilitar el servicio para que inicie en el arranque
sudo systemctl enable go-daemon.service

# Iniciar el servicio inmediatamente
sudo systemctl start go-daemon.service
```

---

## 4. Operación del Servicio

Utilice los siguientes comandos del sistema para gestionar el ciclo de vida del servicio del daemon.

### Iniciar el servicio
```bash
sudo systemctl start go-daemon.service
```

### Detener el servicio
```bash
sudo systemctl stop go-daemon.service
```
*Nota: Al detenerse, el daemon de Go interceptará la señal de apagado y ejecutará su rutina de limpieza de forma automática, eliminando el cronjob de crontab.*

### Reiniciar el servicio
```bash
sudo systemctl restart go-daemon.service
```

### Consultar estado en tiempo real
```bash
sudo systemctl status go-daemon.service
```

### Visualizar bitácora de logs
Para auditar las operaciones del daemon, compilaciones de kernel y eventos de eliminación de contenedores:
```bash
sudo journalctl -u go-daemon.service -f -n 100
```

---

## 5. Verificación de la Instalación

Siga estos pasos para certificar que todos los componentes se han instalado y están operando de manera correcta.

### 5.1. Comprobar Módulo del Kernel e Interfaz `/proc`
Verifique que el módulo del kernel se encuentra cargado en memoria activa:
```bash
lsmod | grep system_processes
```

Confirme que la interfaz virtual expuesta funciona y entrega datos estructurados en formato JSON:
```bash
cat /proc/continfo_pr1_so1_202300694
```

### 5.2. Comprobar Servicios de Infraestructura en Docker
El daemon de Go debe haber levantado Valkey y Grafana de manera transparente. Verifique su estado:
```bash
docker ps --filter "name=valkey" --filter "name=grafana"
```

Debería ver dos contenedores activos mapeados a los puertos `6379` y `3000` respectivamente.

### 5.3. Comprobar Registro del Cronjob de Simulación de Carga
Listar las tareas programadas del usuario `root` para comprobar la agregación en crontab:
```bash
sudo crontab -l
```
Debería observar una línea que invoque al script de creación de contenedores (`create-five-containers.sh`) cada dos minutos. Puede monitorear la salida en tiempo real leyendo su log de ejecución:
```bash
tail -f /home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026/cronjob/create-five-containers.sh.log
```

### 5.4. Auditar la Base de Datos Valkey
Puede conectarse temporalmente al motor Valkey para auditar los datos ingresados utilizando comandos estándar.

*   **Listar las claves registradas:**
    ```bash
    docker exec -it valkey valkey-cli KEYS "*"
    ```
*   **Obtener la memoria total registrada:**
    ```bash
    docker exec -it valkey valkey-cli GET "ram:total"
    ```
*   **Obtener el ranking actual de contenedores que consumen más CPU:**
    ```bash
    docker exec -it valkey valkey-cli ZRANGE "ranking:cpu" 0 -1 WITHSCORES
    ```
*   **Inspeccionar la cola de eliminaciones (Historial de evicción):**
    ```bash
    docker exec -it valkey valkey-cli XRANGE "containers:deleted" - +
    ```

### 5.5. Configuración y Visualización en Grafana
1. Abra su navegador web e ingrese a `http://<IP-DE-SU-SERVIDOR>:3000` (o `http://localhost:3000` si está de forma local).
2. Autentíquese con las credenciales por defecto configuradas en el entorno:
   - **Usuario:** `admin`
   - **Contraseña:** `admin123`
3. Agregue la fuente de datos (Data Source):
   - Seleccione el plugin **Redis** (preinstalado en el contenedor).
   - Configure el parámetro de dirección URL (URL de conexión) apuntando al contenedor de Valkey dentro de la red Docker compartida: `redis://valkey:6379`.
4. Diseñe sus tableros utilizando consultas sobre los Streams de Redis o muestre los rankings directamente utilizando las claves ZSET (`ranking:cpu` y `ranking:ram`).

---

## 6. Resolución de Problemas Comunes (Troubleshooting)

### 6.1. Restricciones e Interferencias de SELinux (Común en Fedora/RHEL)
SELinux está en modo *Enforcing* por defecto en sistemas Red Hat. Esto puede bloquear las llamadas a `insmod` o el acceso al sistema de archivos virtual `/proc` por parte del daemon de Go.

*   **Síntoma:** El servicio de Systemd falla al iniciar, o el comando `cat /proc/continfo_pr1_so1_202300694` retorna *Permission Denied* incluso ejecutándose como `root`.
*   **Solución Temporal:** El daemon intenta ejecutar `setenforce 0` al iniciar de forma automática. Si esto falla, cámbielo manualmente:
    ```bash
    sudo setenforce 0
    ```
*   **Solución Permanente:** Edite el archivo `/etc/selinux/config` y cambie la directiva a permisiva:
    ```text
    SELINUX=permissive
    ```
    Reinicie el servidor para aplicar los cambios de forma permanente.

### 6.2. Error: "Error al abrir/leer el archivo de /proc/continfo_pr1_so1_202300694: no such file or directory"
*   **Causa:** El módulo del kernel no pudo cargarse debido a una falta de concordancia en las cabeceras de compilación.
*   **Solución:**
    1. Asegúrese de tener el paquete de desarrollo correspondiente a la versión exacta del kernel corriendo:
       ```bash
       sudo dnf install -y kernel-devel-$(uname -r)
       ```
    2. Si ha actualizado el kernel recientemente mediante dnf, reinicie el sistema (`sudo reboot`) para iniciar con el nuevo kernel antes de compilar el módulo.
    3. Pruebe compilar de forma manual para ver el mensaje detallado de error del compilador `gcc`:
       ```bash
       cd /home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026/kernel-module
       make
       sudo insmod system-processes.ko
       ```

### 6.3. Error: "[Valkey] Error al conectar: dial tcp 127.0.0.1:6379: connect: connection refused"
*   **Causa:** El contenedor de Valkey no está activo, tarda en levantar, o hay un servicio de Redis local instalado en el host Fedora/RHEL que acapara el puerto 6379.
*   **Solución:**
    1. Compruebe si tiene una instancia local de Redis activa:
       ```bash
       sudo systemctl stop redis
       sudo systemctl disable redis
       ```
    2. Forzar el reinicio de la infraestructura de docker:
       ```bash
       cd /home/sebastian_g/Documents/VACACIONES_JUNIO_2026/SO1/202300694_LAB_SO1_VacJun2026
       docker compose down -v
       docker compose up -d
       ```

### 6.4. Síntoma: No se generan contenedores automáticos tras esperar más de 2 minutos
*   **Causa:** El servicio `crond` de `cronie` no está ejecutándose en el host.
*   **Solución:**
    1. Verifique el estado del servicio cronie:
       ```bash
       sudo systemctl status crond
       ```
    2. Asegúrese de que el script tenga permisos de ejecución y revise los logs generados en `cronjob/create-five-containers.sh.log`.

### 6.5. Error en Systemd: "go-daemon.service: Changing to the requested working directory failed: No such file or directory"
*   **Causa:** La directiva `WorkingDirectory` en `/etc/systemd/system/go-daemon.service` es incorrecta o no coincide exactamente con la ubicación real del código fuente en su disco.
*   **Solución:** Confirme la ruta ejecutando `pwd` desde la raíz del proyecto y edite el archivo del servicio con el valor correspondiente.

---

## 7. Anexos: Capturas de Pantalla de Referencia


1. **Logs del daemon de Go:**
   ![Compilación e Inserción de Módulo](/docs/img/compilacion_y_carga.png)
   ![Logs de contenedores](/docs/img/logs_contenedores.png)

2. **Estado activo (running) del servicio de Systemd:**
   ![Estado del Daemon en Systemd](/docs/img/estado_servicio_systemd.png)

3. **Salida del proc:**
   ![Contenedores Activos en Docker](/docs/img/proc.png)

4. **Consulta y auditoría de claves en la base de datos de Valkey:**
   ![Estructuras de Datos en Valkey](/docs/img/valkey_datos.png)

5. **Tablero y visualización de métricas y streams en Grafana:**
   ![Métricas en Dashboard de Grafana](/docs/img/grafana_dashboard.png)

