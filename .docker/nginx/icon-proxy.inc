# Shared by the icon locations of default.conf: the shop's icon from the API's
# public URL, else the static file of the same name (@icon).
proxy_pass $cwmerch_api;
proxy_ssl_server_name on;
proxy_set_header X-Forwarded-Host $host;
proxy_set_header X-Forwarded-Proto $scheme;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_connect_timeout 2s;
proxy_read_timeout 10s;
proxy_intercept_errors on;
error_page 400 401 403 404 429 500 502 503 504 =200 @icon;
