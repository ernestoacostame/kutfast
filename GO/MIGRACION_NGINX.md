# Guía de migración de KutFast (PHP → Go)

Esta guía está adaptada exactamente a tu arquitectura real:
- **VPS (`proxy-casa`):** `https://ernestoacosta.me` → WireGuard (`10.0.0.1` → `10.0.0.2:80`).
- **Servidor en casa (`ernestoacosta.conf`):** Nginx escuchando en `:80` sirviendo `ernestoacosta.me` con `/kutfast/`.

---

## 1. ¿Hay que cambiar algo en el VPS?
**No.** En [proxy-casa](file:///home/elav/Developer/KutStudio/GO/Servidor/vps_backup_2026-12-13_2330/etc/nginx/sites-available/proxy-casa#L120-L129), `ernestoacosta.me` ya reenvía todo el tráfico hacia `http://10.0.0.2:80` con `client_max_body_size 520M`. No necesitas tocar nada ahí.

---

## 2. Compilar el binario de Go (una sola vez por release)
En tu PC (si estás en Arch Linux, instala Go primero con `sudo pacman -S go`):

```bash
cd /home/elav/Developer/KutStudio/GO/kutfast
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o kutfast .
```

Esto genera **un único binario estático** `kutfast` (~10 MB) con todos los CSS, fuentes, iconos, `manifest.json`, `sw.js` y plantillas HTML embebidos dentro.

---

## 3. Instalar en tu servidor en casa (solo esta vez)

1. Crea `/opt/kutfast` y copia el binario y la configuración:
   ```bash
   sudo mkdir -p /opt/kutfast
   sudo cp kutfast /opt/kutfast/kutfast
   sudo chmod +x /opt/kutfast/kutfast
   sudo cp config.example.json /opt/kutfast/config.json
   ```
2. Edita `/opt/kutfast/config.json` y comprueba tus datos:
   - `listen_addr`: `"127.0.0.1:8091"`
   - `base_path`: `"/kutfast"`
   - `data_dir`: `"/var/www/html/ernestoacosta/kutfast"` *(así reutiliza directamente tus `podcasts.json`, `local_drafts.json` y `templates.json` actuales sin perder nada)*
   - `kutpod_url`: `"https://www.tupodcast.com"`
   - `default_slug`: el slug de tu podcast principal
3. Instala y arranca el servicio `systemd`:
   ```bash
   sudo cp deploy/kutfast.service /etc/systemd/system/kutfast.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now kutfast
   sudo systemctl status kutfast
   ```

---

## 4. Cambio en Nginx (servidor en casa: `/etc/nginx/sites-available/ernestoacosta.conf`)

En tu archivo [ernestoacosta.conf](file:///home/elav/Developer/KutStudio/GO/Servidor/2026-12-14/etc/nginx/sites-available/ernestoacosta.conf#L25-L38), **reemplaza** estas líneas antiguas de PHP:

```nginx
    # KutPod Publisher — /kutfast/
    location /kutfast/ {
        index index.php;
        try_files $uri $uri/ /kutfast/index.php?$args;
    }

    location ~ ^/kutfast/(config|auth|kutpod|drafts_store|templates_store|podcasts_store)\.php$ {
        deny all;
        return 404;
    }

    location ~ ^/kutfast/.*\.json$ { deny all; return 404; }
    location ^~ /kutfast/tmp/ { deny all; return 404; }
```

**Por este bloque único:**

```nginx
    # KutFast (Go) — /kutfast/
    location = /kutfast {
        return 301 /kutfast/;
    }

    location ^~ /kutfast/ {
        proxy_pass http://127.0.0.1:8091;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 600;
        proxy_send_timeout 600;
    }
```

> [!NOTE]
> El modificador `^~` es importante: hace que Nginx envíe `/kutfast/index.php` también al servicio de Go en lugar de mandarlo al bloque `location ~ \.php$` de abajo. El resto de tu web en `ernestoacosta.me` sigue intacto.

Valida y recarga Nginx:
```bash
sudo nginx -t && sudo systemctl reload nginx
```

---

## 5. Cómo comprobar que funciona
1. Abre `https://ernestoacosta.me/kutfast/` en el navegador.
2. Verifica que aparecen tus podcasts, plantillas y borradores locales actuales.
3. Prueba el login (incluido 2FA/TOTP si lo tienes activado en KutPod) y sube un episodio de prueba para confirmar que `ffmpeg` normaliza a LUFS correctamente bajo `www-data`.
4. Cuando estés 100% seguro, puedes borrar los `.php` viejos de `/var/www/html/ernestoacosta/kutfast/` (dejando solo `podcasts.json`, `local_drafts.json`, `templates.json` y `tmp/`).
