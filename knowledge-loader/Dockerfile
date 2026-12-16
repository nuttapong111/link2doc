FROM caddy:2-alpine
COPY index.html /srv/index.html
EXPOSE 8080
CMD ["sh", "-c", "caddy file-server --root /srv --listen :${PORT:-8080}"]
