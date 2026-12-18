#!/usr/bin/env bash
# ============================================================================
# KutSocial · Release Script (Compatible con Submódulos y Repositorios Standalone)
# ============================================================================
# Uso:
#   ./release.sh 2.0.50              → release con notas vacías
#   ./release.sh 2.0.50 "Changelog"  → release con notas
#   ./release.sh patch               → auto-bump patch (2.0.49 → 2.0.50)
#   ./release.sh minor               → auto-bump minor (2.0.49 → 2.1.0)
#   ./release.sh major               → auto-bump major (2.0.49 → 3.0.0)
#
# Requisitos: git, gh (GitHub CLI autenticado)
# ============================================================================

set -euo pipefail

KUTSOCIAL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$KUTSOCIAL_DIR"

VERSION_FILE="$KUTSOCIAL_DIR/PHP/version.php"
VERSION_JSON="$KUTSOCIAL_DIR/version.json"

# Verificar que estamos en un repositorio Git válido
if ! git rev-parse --is-inside-work-tree &>/dev/null; then
  echo "❌ Error: No se detectó un repositorio git en $KUTSOCIAL_DIR."
  exit 1
fi

# --- Leer versión actual ---
CURRENT=$(grep -oP "KUTSOCIAL_VERSION',\s*'\K[0-9.]+" "$VERSION_FILE")
echo "📦 Versión actual de KutSocial: v$CURRENT"

# --- Calcular nueva versión ---
if [[ -z "${1:-}" ]]; then
  echo "Uso: $0 <version|patch|minor|major> [notas]"
  echo "  Ejemplos:"
  echo "    $0 patch              → $(echo "$CURRENT" | awk -F. '{print $1"."$2"."$3+1}')"
  echo "    $0 minor              → $(echo "$CURRENT" | awk -F. '{print $1"."$2+1".0"}')"
  echo "    $0 major              → $(echo "$CURRENT" | awk -F. '{print $1+1".0.0"}')"
  echo "    $0 2.0.50 \"Mi changelog\""
  exit 1
fi

INPUT="$1"
NOTES="${2:-}"

case "$INPUT" in
  patch) NEW=$(echo "$CURRENT" | awk -F. '{print $1"."$2"."$3+1}') ;;
  minor) NEW=$(echo "$CURRENT" | awk -F. '{print $1"."$2+1".0"}') ;;
  major) NEW=$(echo "$CURRENT" | awk -F. '{print $1+1".0.0"}') ;;
  *)     NEW="$INPUT" ;;
esac

# --- Validar formato de versión ---
if [[ ! "$NEW" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "❌ Error: La versión '$NEW' no es válida. Debe tener el formato X.Y.Z o usar: patch, minor, major."
  exit 1
fi

echo "🚀 Nueva versión: v$NEW"
echo ""

# --- Confirmar ---
read -rp "¿Continuar? (s/N) " confirm
if [[ "$confirm" != "s" && "$confirm" != "S" ]]; then
  echo "Cancelado."
  exit 0
fi

# --- 1. Actualizar version.php y version.json ---
sed -i "s/KUTSOCIAL_VERSION',\s*'$CURRENT'/KUTSOCIAL_VERSION', '$NEW'/" "$VERSION_FILE"

if [[ -f "$VERSION_JSON" ]]; then
  sed -i "s/\"version\": \"[^\"]*\"/\"version\": \"$NEW\"/" "$VERSION_JSON"
  sed -i "s|\"zip_url\": \"[^\"]*\"|\"zip_url\": \"https://github.com/ernestoacostame/kutsocial/releases/download/v$NEW/kutsocial-v$NEW.zip\"|" "$VERSION_JSON"
  if [[ -n "$NOTES" ]]; then
    python3 -c "
import json, sys
p = sys.argv[1]
with open(p, 'r') as f:
    d = json.load(f)
d['changelog'] = sys.argv[2]
with open(p, 'w') as f:
    json.dump(d, f, indent=2, ensure_ascii=False)
" "$VERSION_JSON" "$NOTES"
  fi
fi

echo "✅ Archivos de versión actualizados a $NEW"

# --- 2. Git: commit + tag dentro del repositorio de KutSocial ---
UNSTAGED=$(git status --porcelain | grep -vE '(version\.php|version\.json)' | wc -l || true)

if [[ "$UNSTAGED" -gt 0 ]]; then
  echo "📋 Hay $UNSTAGED archivo(s) modificados o nuevos sin stage."
  read -rp "¿Incluirlos en este release? (s/N) " inc
  if [[ "$inc" == "s" || "$inc" == "S" ]]; then
    git add -A
  fi
fi

# Siempre incluir archivos de versión
git add PHP/version.php
[[ -f "$VERSION_JSON" ]] && git add version.json

git commit -m "Release KutSocial v$NEW"
git tag -a "v$NEW" -m "KutSocial v$NEW"
echo "✅ Commit y tag v$NEW creados"

# --- 3. Crear el ZIP de producción limpio (ahora con todos los archivos recién añadidos ya en git) ---
ZIP_NAME="kutsocial-v${NEW}.zip"
ZIP_PATH="/tmp/$ZIP_NAME"

STAGE_DIR=$(mktemp -d)
cd "$KUTSOCIAL_DIR"

# Copiar solo archivos rastreados por git dentro de PHP/ (excluye data/, configs locales, tests)
git ls-files -z -- PHP/ \
  | grep -zZv -e '^PHP/data/' -e '^PHP/\.htaccess$' -e '^PHP/scratch/' \
    -e '^PHP/test/' -e '^PHP/tests/' \
  | python3 -c "
import sys, os, shutil
stage = sys.argv[1]
for raw in sys.stdin.buffer.read().split(b'\0'):
    if not raw: continue
    rel = raw.decode('utf-8')
    out_rel = rel[4:] if rel.startswith('PHP/') else rel
    dst = os.path.join(stage, out_rel)
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    shutil.copy2(rel, dst)
" "${STAGE_DIR}"

# Empaquetar con python3 (o bsdtar si está disponible)
cd "$STAGE_DIR"
python3 -c "
import zipfile, os
with zipfile.ZipFile('$ZIP_PATH', 'w', zipfile.ZIP_DEFLATED) as z:
    for root, dirs, files in os.walk('.'):
        for file in files:
            filepath = os.path.join(root, file)
            arcname = os.path.relpath(filepath, '.')
            z.write(filepath, arcname)
"
rm -rf "$STAGE_DIR"

# IMPORTANTE: Regresar siempre al directorio del repositorio
cd "$KUTSOCIAL_DIR"

ZIP_SIZE=$(du -h "$ZIP_PATH" | cut -f1)
echo "✅ ZIP creado: $ZIP_NAME ($ZIP_SIZE)"

# --- 4. Push al repositorio de KutSocial ---
BRANCH=$(git branch --show-current || git rev-parse --abbrev-ref HEAD || echo "main")
git push origin "$BRANCH"
git push origin "v$NEW"
echo "✅ Pushed a GitHub (rama: $BRANCH)"

# --- 5. Crear GitHub Release con el ZIP adjunto ---
if [[ -z "$NOTES" ]]; then
  PREV_TAG=$(git tag -l 'v*' --sort=-v:refname | grep -v "v$NEW" | head -1 || true)
  if [[ -n "$PREV_TAG" ]]; then
    NOTES=$(git log "${PREV_TAG}..v${NEW}" --oneline --no-merges 2>/dev/null | head -20 || true)
    if [[ -z "$NOTES" ]]; then
      NOTES="Release v$NEW"
    fi
  else
    NOTES="Release v$NEW"
  fi
fi

gh release create "v$NEW" "$ZIP_PATH" \
  --repo "ernestoacostame/kutsocial" \
  --title "KutSocial v$NEW" \
  --notes "$NOTES"

# Invalida la caché en el servidor central de actualizaciones inmediatamente
curl -s "https://kutstudio.org/updates/?app=kutsocial&action=check&nocache=1" >/dev/null 2>&1 || true

echo ""
echo "✅ Release v$NEW publicada exitosamente en GitHub con $ZIP_NAME adjunto"
echo "   https://github.com/ernestoacostame/kutsocial/releases/tag/v$NEW"

# --- Limpiar ---
rm -f "$ZIP_PATH"
