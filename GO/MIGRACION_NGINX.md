# Guía de migración de KutSocial (PHP → Go)

Adaptada a tu servidor real:
- **Servidor en casa (`kutsocial.conf`):** `kutsocial.ernestoacosta.org` en `:80` con `root /home/html/kutsocial`.

---

## 1. ¿Hay que cambiar algo en el VPS?
Si `kutsocial.ernestoacosta.org` ya apunta a tu VPS y está en `proxy-casa` reenviando a `10.0.0.2:80`, **no hace falta cambiar nada en el VPS**. (Si aún no estaba en `proxy-casa`, añade un bloque `server` para `kutsocial.ernestoacosta.org` apuntando a `http://10.0.0.2:80`).

---

## 2. Compilar el binario de Go
En tu PC con Go instalado:

```bash
cd /home/elav/Developer/KutStudio/GO/kutsocial
go mod tidy
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o kutsocial .
```

Usa `modernc.org/sqlite` (SQLite puro en Go, sin CGO), así que genera un único binario estático.

---

## 3. Instalar en tu servidor en casa

1. Crea `/opt/kutsocial` y copia binario + config:
   ```bash
   sudo mkdir -p /opt/kutsocial
   sudo install -m 755 kutsocial /opt/kutsocial/kutsocial
   sudo cp config.example.json /opt/kutsocial/config.json
   ```
2. Edita `/opt/kutsocial/config.json`:
   - `listen_addr`: `"127.0.0.1:8094"`
   - `data_dir`: `"/home/html/kutsocial"`
   - `db_driver`: `"pgsql"` *(soporta `"pgsql"` para PostgreSQL o `"sqlite"`)*
   - `db_host`: `"127.0.0.1"`, `db_port`: `"5432"`, `db_name`, `db_user`, `db_pass` *(los mismos datos de tu `config.php` actual)*
   - `domain`: `"kutsocial.ernestoacosta.org"`
3. Verifica permisos sobre `/home/html/kutsocial/data`:
   ```bash
   sudo chown -R www-data:www-data /home/html/kutsocial/data
   ```
4. Instala y arranca `systemd`:
   ```bash
   sudo cp deploy/kutsocial.service /etc/systemd/system/kutsocial.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now kutsocial
   sudo systemctl status kutsocial
   ```

---

## 4. Cambio en Nginx (`/etc/nginx/sites-available/kutsocial.conf`)

En [kutsocial.conf](file:///home/elav/Developer/KutStudio/GO/Servidor/2026-12-14/etc/nginx/sites-available/kutsocial.conf), reemplaza el bloque `server { ... }` por este (mantiene `/data/uploads/` estático y desactiva el buffering para que el SSE en tiempo real `/api/v1/streaming` funcione al instante):

```nginx
server {
    listen 80;
    server_name kutsocial.ernestoacosta.org;

    root /home/html/kutsocial;
    charset utf-8;
    client_max_body_size 100M;

    access_log /var/log/nginx/kutsocial.access.log;
    error_log  /var/log/nginx/kutsocial.error.log;

    set_real_ip_from 10.0.0.1;
    real_ip_header X-Forwarded-For;
    real_ip_recursive on;

    location ~ /\.(?!well-known) {
        deny all; access_log off; log_not_found off;
    }

    # Archivos multimedia subidos directamente desde disco
    location ^~ /data/uploads/ {
        expires 30d;
        add_header Cache-Control "public, immutable";
        try_files $uri =404;
    }

    # Streaming SSE en tiempo real sin buffering
    location ^~ /api/v1/streaming {
        proxy_pass http://127.0.0.1:8094;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }

    # Todo lo demás hacia Go
    location / {
        proxy_pass http://127.0.0.1:8094;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 600s;
        proxy_send_timeout 600s;
    }
}
```

Valida y recarga Nginx:
```bash
sudo nginx -t && sudo systemctl reload nginx
```

---

## 5. Dependencias del sistema en el servidor (Backups y Vídeo)

El binario `kutsocial` es autocontenido para la web, ActivityPub y SQLite, pero si usas **backups desde el panel** o **transcodificación de vídeo**, el servidor donde corre el binario debe tener instaladas estas utilidades en el `PATH` del sistema:

- **Transcodificación de vídeo (`ffmpeg`)**: convierte vídeos subidos a MP4/H.264 compatible con navegadores.
- **Backups de PostgreSQL (`pg_dump`)**: requerido si `db_driver` es `"pgsql"`.
- **Backups de MariaDB / MySQL (`mysqldump`)**: requerido si `db_driver` es `"mysql"`.
- **Backups de SQLite**: no requiere herramientas externas (el binario copia el archivo `.db` directamente).

En **Debian / Ubuntu**, instala lo que corresponda a tu motor de base de datos:

```bash
# Vídeo + cliente PostgreSQL (si usas PostgreSQL)
sudo apt update
sudo apt install -y ffmpeg postgresql-client

# O si usas MariaDB / MySQL en lugar de PostgreSQL:
sudo apt install -y ffmpeg mariadb-client
```

Verifica que los binarios estén disponibles para el usuario del servicio (`www-data` / `systemd`):

```bash
which ffmpeg pg_dump mysqldump
ffmpeg -version | head -n 1
```
