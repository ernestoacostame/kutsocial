<?php
/**
 * KutSocial - Punto de entrada y Enrutador Frontal
 */

// Normalizar HTTPS detrás de proxy inverso
if (isset($_SERVER['HTTP_X_FORWARDED_PROTO']) && $_SERVER['HTTP_X_FORWARDED_PROTO'] === 'https') {
    $_SERVER['HTTPS'] = 'on';
}

// Cabeceras de Seguridad Globales (Mitigación de MitM, Secuestro y Clickjacking)
header("X-Content-Type-Options: nosniff");
header("X-Frame-Options: SAMEORIGIN");
header("Referrer-Policy: strict-origin-when-cross-origin");
if (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') {
    header("Strict-Transport-Security: max-age=63072000; includeSubDomains; preload");
}

// 1. Validar instalación
if (!file_exists(__DIR__ . '/config.php')) {
    // Si no está instalado y no está accediendo al instalador, redirigir
    $requestUri = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
    if ($requestUri !== '/install.php' && !str_starts_with($requestUri, '/assets/')) {
        header("Location: /install.php");
        exit;
    }
    // Si está intentando cargar el instalador, permitir continuar
    return;
}

// 2. Cargar configuración y clases
require_once __DIR__ . '/config.php';
require_once __DIR__ . '/version.php';
if (!defined('KUTSOCIAL_ROOT')) {
    define('KUTSOCIAL_ROOT', __DIR__);
}

// Servir /assets/*.css y /assets/pages.js con caché inmutable y ETag sin tocar la BD
$rawPath = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
$fastAssetMap = [
    '/assets/pages.css' => [__DIR__ . '/src/views/pages/pages.css', 'text/css; charset=utf-8'],
    '/assets/pages.js' => [__DIR__ . '/src/views/pages/pages.js', 'application/javascript; charset=utf-8'],
    '/assets/admin.css' => [__DIR__ . '/assets/admin.css', 'text/css; charset=utf-8'],
    '/assets/theme-mastodon.css' => [__DIR__ . '/assets/theme-mastodon.css', 'text/css; charset=utf-8'],
    '/assets/m5-features.css' => [__DIR__ . '/src/views/pages/m5-features.css', 'text/css; charset=utf-8'],
    '/assets/fonts.css' => [__DIR__ . '/assets/fonts.css', 'text/css; charset=utf-8'],
    '/assets/js/purify.min.js' => [__DIR__ . '/assets/js/purify.min.js', 'application/javascript; charset=utf-8'],
];
if (!isset($fastAssetMap[$rawPath]) && preg_match('#^/assets/fonts/([a-zA-Z0-9._-]+\.woff2?)$#', (string)$rawPath, $fm)) {
    $fastAssetMap[$rawPath] = [__DIR__ . '/assets/fonts/' . $fm[1], str_ends_with($fm[1], '.woff2') ? 'font/woff2' : 'font/woff'];
}
if (isset($fastAssetMap[$rawPath])) {
    [$assetFile, $mime] = $fastAssetMap[$rawPath];
    if (is_file($assetFile)) {
        $ver = defined('KUTSOCIAL_VERSION') ? KUTSOCIAL_VERSION : '1.0.0';
        $etag = '"' . md5($ver . ':' . @filemtime($assetFile) . ':' . @filesize($assetFile)) . '"';
        header('Content-Type: ' . $mime);
        header('Cache-Control: public, max-age=31536000, immutable');
        header('ETag: ' . $etag);
        $ifNoneMatch = $_SERVER['HTTP_IF_NONE_MATCH'] ?? '';
        if ($ifNoneMatch !== '' && (trim($ifNoneMatch) === $etag || str_contains($ifNoneMatch, $etag))) {
            http_response_code(304);
            exit;
        }
        readfile($assetFile);
        exit;
    }
    http_response_code(404);
    exit;
}

// Autocargar clases del núcleo por si config.php no tiene autoloader
spl_autoload_register(function ($class) {
    $prefix = 'KutSocial\\';
    $base_dir = __DIR__ . '/src/';
    $len = strlen($prefix);
    if (strncmp($prefix, $class, $len) !== 0) {
        return;
    }
    $relative_class = substr($class, $len);
    $file = $base_dir . str_replace('\\', '/', $relative_class) . '.php';
    if (file_exists($file)) {
        require_once $file;
    }
});

// Cargar sistema de internacionalización
if (file_exists(__DIR__ . '/src/I18n.php')) {
    require_once __DIR__ . '/src/I18n.php';
}

// Funciones globales seguras de fallback si I18n no se ha podido cargar
if (!function_exists('__')) {
    function __(string $key, $fallback = '', array $replace = []): string {
        if (is_array($fallback)) {
            $replace = $fallback;
            $fallback = '';
        }
        if (class_exists('\\KutSocial\\I18n')) {
            return htmlspecialchars(\KutSocial\I18n::t($key, $fallback, $replace), ENT_QUOTES, 'UTF-8');
        }
        return htmlspecialchars((string)$fallback !== '' ? (string)$fallback : $key, ENT_QUOTES, 'UTF-8');
    }
}
if (!function_exists('__raw')) {
    function __raw(string $key, $fallback = '', array $replace = []): string {
        if (is_array($fallback)) {
            $replace = $fallback;
            $fallback = '';
        }
        if (class_exists('\\KutSocial\\I18n')) {
            return \KutSocial\I18n::t($key, $fallback, $replace);
        }
        return (string)$fallback !== '' ? (string)$fallback : $key;
    }
}

use KutSocial\Router;
use KutSocial\Database;
use KutSocial\UpdaterService;
use KutSocial\I18n;
use KutSocial\Controllers\MastodonApiController;
use KutSocial\Controllers\ActivityPubController;
use KutSocial\Controllers\AdminController;

// 3. Inicializar base de datos
try {
    if (defined('KUTSOCIAL_DB_PATH') && KUTSOCIAL_DB_PATH !== '') {
        Database::setDbPath(KUTSOCIAL_DB_PATH);
    }
    Database::runMigrations();
} catch (Exception $e) {
    http_response_code(500);
    exit("Fallo crítico de base de datos: " . $e->getMessage());
}

// Iniciar sesión segura para el cliente web y rutas administrativas
$requestUri = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
if (!str_starts_with($requestUri, '/api/') && !str_starts_with($requestUri, '/.well-known/')) {
    AdminController::startSecureSession();
}

// 4. Configurar Enrutador
$router = new Router();

$renderFrontend = function() {
    $db = Database::connect();
    
    // Obtener datos del usuario propietario local (único usuario del cliente)
    $stmtOwner = $db->query("SELECT * FROM accounts WHERE (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' AND username = 'iam' ORDER BY id ASC LIMIT 1");
    $localUser = $stmtOwner->fetch();
    if (!$localUser) {
        $stmtOwner = $db->query("SELECT * FROM accounts WHERE (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' ORDER BY id ASC LIMIT 1");
        $localUser = $stmtOwner->fetch();
    }
    
    $userLists = [];
    $userCollections = [];
    $userHashtags = [];
    
    if ($localUser) {
        // Cargar listas
        $stmtLists = $db->prepare("SELECT * FROM lists WHERE account_id = ? ORDER BY title ASC");
        $stmtLists->execute([$localUser['id']]);
        $userLists = $stmtLists->fetchAll();
        
        // Cargar colecciones
        $stmtCol = $db->prepare("SELECT * FROM collections WHERE account_id = ? ORDER BY title ASC");
        $stmtCol->execute([$localUser['id']]);
        $userCollections = $stmtCol->fetchAll();
        
        // Cargar hashtags seguidos
        $stmtTags = $db->prepare("SELECT hashtag FROM followed_hashtags WHERE account_id = ? ORDER BY id DESC");
        $stmtTags->execute([$localUser['id']]);
        $userHashtags = $stmtTags->fetchAll(PDO::FETCH_COLUMN);
    }

    // Determinar la sección activa según la ruta
    $uri = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
    $uri = rtrim($uri, '/');
    if (empty($uri)) {
        $uri = '/home';
    }
    
    $section = 'feed';
    $currentTimeline = 'home';
    $activeProfileViewId = null;
    $activeThreadId = null;
    
    if ($uri === '/public') {
        $section = 'feed';
        $currentTimeline = 'public';
    } elseif ($uri === '/home') {
        $section = 'feed';
        $currentTimeline = 'home';
    } elseif ($uri === '/catchup') {
        $section = 'catchup';
        $currentTimeline = 'catchup';
    } elseif ($uri === '/local') {
        $section = 'feed';
        $currentTimeline = 'local';
    } elseif ($uri === '/bookmarks') {
        $section = 'feed';
        $currentTimeline = 'bookmarks';
    } elseif ($uri === '/direct') {
        $section = 'feed';
        $currentTimeline = 'direct';
    } elseif ($uri === '/notifications') {
        $section = 'notifications';
    } elseif ($uri === '/lists') {
        $section = 'lists';
    } elseif ($uri === '/collections') {
        $section = 'collections';
    } elseif ($uri === '/followed-hashtags') {
        $section = 'followed-hashtags';
    } elseif ($uri === '/profile') {
        $section = 'profile';
    } elseif ($uri === '/users-list') {
        $section = 'users-list';
    } elseif ($uri === '/search-results') {
        $section = 'search-results';
    } elseif (str_starts_with($uri, '/list_')) {
        $section = 'feed';
        $currentTimeline = substr($uri, 1); // e.g. list_3
    } elseif (str_starts_with($uri, '/tag_')) {
        $section = 'feed';
        $currentTimeline = substr($uri, 1); // e.g. tag_linux
    } elseif (preg_match('#^/@([^/]+)/(?:statuses/)?([0-9a-zA-Z]+)$#', $uri, $tootMatch)) {
        $section = 'thread-view';
        $activeThreadId = $tootMatch[2];
    } elseif (str_contains($uri, '/statuses/')) {
        $section = 'thread-view';
        $parts = explode('/', $uri);
        $activeThreadId = end($parts);
    } elseif (str_starts_with($uri, '/@')) {
        $section = 'profile-view';
        $usernameWithAt = substr($uri, 2);
        if (str_starts_with($usernameWithAt, 'id-')) {
            $activeProfileViewId = (int)substr($usernameWithAt, 3);
        } else {
            // Intentar resolver ID en DB local
            $parts = explode('@', $usernameWithAt);
            $uname = $parts[0];
            $udomain = $parts[1] ?? null;
            if ($udomain) {
                $stmt = $db->prepare("SELECT id FROM accounts WHERE username = ? AND domain = ? LIMIT 1");
                $stmt->execute([$uname, $udomain]);
            } else {
                $stmt = $db->prepare("SELECT id FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') ORDER BY CASE WHEN password_hash IS NOT NULL AND password_hash != '' THEN 0 ELSE 1 END ASC, id ASC LIMIT 1");
                $stmt->execute([$uname]);
            }
            $activeProfileViewId = $stmt->fetchColumn() ?: null;
        }
    }

    // La columna derecha se muestra en Inicio, Timeline local, Catchup, Federación pública, Notificaciones, Mensajes privados e Hilo de conversación
    $showRightSidebar = ($section === 'catchup') 
        || ($section === 'notifications') 
        || ($section === 'thread-view')
        || ($section === 'feed' && in_array($currentTimeline, ['home', 'local', 'public', 'catchup', 'direct']));

    $enabledNavItems = \KutSocial\Controllers\AdminController::getEnabledNavItems();
    $path = __DIR__ . '/src/views/frontend.html';
    if (file_exists($path)) {
        // Evaluar frontend.html como PHP (permite los includes de las vistas)
        ob_start();
        include $path;
        $html = ob_get_clean();

        $version = \KutSocial\Database::getVersion();
        
        $stmtGiphy = $db->prepare("SELECT value FROM options WHERE key = 'giphy_api_key' LIMIT 1");
        $stmtGiphy->execute();
        $giphyApiKey = $stmtGiphy->fetchColumn() ?: '';
        
        // Inyectar variables globales en el head para el JS
        $currentLang = I18n::getLang();
        $i18nStrings = json_encode(I18n::getAll(), JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

        $currentUserData = json_encode($localUser ? [
            'id' => (string)$localUser['id'],
            'username' => $localUser['username'],
            'display_name' => $localUser['display_name'] ?: $localUser['username']
        ] : null, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

        $jsFlags = JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP;
        $jsLang = json_encode($currentLang, $jsFlags);
        $jsThreadId = $activeThreadId ? json_encode((string)$activeThreadId, $jsFlags) : 'null';
        $jsGiphyKey = json_encode($giphyApiKey, $jsFlags);

        $jsGlobals = "
    <script>
        window.KUTSOCIAL_LANG = {$jsLang};
        window.KUTSOCIAL_I18N = {$i18nStrings};
        window.KUTSOCIAL_VERSION = '{$version}';
        window.KUTSOCIAL_CURRENT_USER = {$currentUserData};
        window.KUTSOCIAL_ACTIVE_SECTION = " . json_encode($section, JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP) . ";
        window.KUTSOCIAL_CURRENT_TIMELINE = " . json_encode($currentTimeline, JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP) . ";
        window.KUTSOCIAL_ACTIVE_PROFILE_VIEW_ID = " . ($activeProfileViewId ? json_encode($activeProfileViewId, JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP) : "null") . ";
        window.KUTSOCIAL_ACTIVE_THREAD_ID = {$jsThreadId};
        window.KUTSOCIAL_USER_LISTS = " . json_encode($userLists, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . ";
        window.KUTSOCIAL_USER_COLLECTIONS = " . json_encode($userCollections, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . ";
        window.KUTSOCIAL_USER_HASHTAGS = " . json_encode($userHashtags, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . ";
        window.KUTSOCIAL_SHOW_RIGHT_SIDEBAR = " . ($showRightSidebar ? 'true' : 'false') . ";
        window.GIPHY_API_KEY = {$jsGiphyKey};
    </script>
        ";
        $html = str_replace('<head>', "<head>\n" . $jsGlobals, $html);

        try {
            // Si el administrador está logueado en la sesión de backend, generamos un token automático para el frontend
            if (session_status() === PHP_SESSION_ACTIVE && isset($_SESSION['admin_account_id'])) {
                $adminId = (int)$_SESSION['admin_account_id'];
                $stmtAdmin = $db->prepare("SELECT id FROM accounts WHERE id = ? LIMIT 1");
                $stmtAdmin->execute([$adminId]);
                if ($stmtAdmin->fetch()) {
                    $autoToken = $_SESSION['kutsocial_auto_token'] ?? '';
                    $validAutoToken = false;
                    if ($autoToken !== '') {
                        $chkTok = $db->prepare("SELECT 1 FROM oauth_tokens WHERE token_hash = ? AND account_id = ? AND revoked_at IS NULL AND expires_at >= ? LIMIT 1");
                        $chkTok->execute([hash('sha256', $autoToken), $adminId, time()]);
                        $validAutoToken = (bool)$chkTok->fetchColumn();
                    }
                    if (!$validAutoToken) {
                        $autoToken = bin2hex(random_bytes(32));
                        $insTok = $db->prepare("INSERT INTO oauth_tokens (token_hash, client_id, account_id, scopes, expires_at) VALUES (?, NULL, ?, 'read write follow push', ?)");
                        $insTok->execute([hash('sha256', $autoToken), $adminId, time() + 86400]);
                        $_SESSION['kutsocial_auto_token'] = $autoToken;
                    }
                    $autoTokenJson = json_encode($autoToken, $jsFlags);
                    $html = str_replace('<head>', "<head>\n    <script>window.KUTSOCIAL_AUTO_TOKEN = {$autoTokenJson};</script>", $html);
                }
            }

            $stmt = $db->query("SELECT id, username, locked, display_name, indexable FROM accounts WHERE (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' AND username = 'iam' ORDER BY id ASC LIMIT 1");
            $owner = $stmt->fetch();
            if (!$owner) {
                $stmt = $db->query("SELECT id, username, locked, display_name, indexable FROM accounts WHERE (domain IS NULL OR domain = '') ORDER BY id ASC LIMIT 1");
                $owner = $stmt->fetch();
            }
            if ($owner) {
                if (isset($owner['indexable']) && !$owner['indexable']) {
                    $noindexTag = '<meta name="robots" content="noindex, nofollow">';
                    $html = str_replace('<head>', "<head>\n    " . $noindexTag, $html);
                }
                $ownerData = json_encode([
                    'id' => (string)$owner['id'],
                    'username' => $owner['username'],
                    'locked' => (bool)$owner['locked'],
                    'display_name' => $owner['display_name'] ?: $owner['username']
                ]);
                $html = str_replace('<head>', "<head>\n    <script>window.KUTSOCIAL_OWNER = {$ownerData};</script>", $html);
            }
        } catch (\Exception $e) {
            // Ignorar errores de base de datos
        }
        Router::html($html);
    } else {
        Router::html("<h2>Frontend no encontrado.</h2>", 404);
    }
};

$renderPagesFrontend = function() {
    $db = Database::connect();
    
    // Obtener datos del usuario propietario local
    $stmtOwner = $db->query("SELECT * FROM accounts WHERE (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' AND username = 'iam' ORDER BY id ASC LIMIT 1");
    $localUser = $stmtOwner->fetch();
    if (!$localUser) {
        $stmtOwner = $db->query("SELECT * FROM accounts WHERE (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' ORDER BY id ASC LIMIT 1");
        $localUser = $stmtOwner->fetch();
    }
    
    $userLists = [];
    $userCollections = [];
    $userHashtags = [];
    
    if ($localUser) {
        $stmtLists = $db->prepare("SELECT * FROM lists WHERE account_id = ? ORDER BY title ASC");
        $stmtLists->execute([$localUser['id']]);
        $userLists = $stmtLists->fetchAll();
        
        $stmtCol = $db->prepare("SELECT * FROM collections WHERE account_id = ? ORDER BY title ASC");
        $stmtCol->execute([$localUser['id']]);
        $userCollections = $stmtCol->fetchAll();
        
        $stmtTags = $db->prepare("SELECT hashtag FROM followed_hashtags WHERE account_id = ? ORDER BY id DESC");
        $stmtTags->execute([$localUser['id']]);
        $userHashtags = $stmtTags->fetchAll(PDO::FETCH_COLUMN);
    }

    // Determinar la sección activa según la ruta bajo /p
    $uri = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
    $uri = rtrim($uri, '/');
    if (str_starts_with($uri, '/p/')) {
        $subUri = substr($uri, 2);
    } elseif ($uri === '/p') {
        $subUri = '/public';
    } else {
        $subUri = $uri;
    }
    if (empty($subUri)) {
        $subUri = '/public';
    }
    
    $section = 'feed';
    $currentTimeline = 'public';
    $activeProfileViewId = null;
    $activeThreadId = null;
    $contentView = 'feed.php';
    $pageTitle = 'KutSocial - Cliente Web';
    
    if ($subUri === '/public') {
        $section = 'feed';
        $currentTimeline = 'public';
        $contentView = 'feed.php';
        $pageTitle = 'Federación Pública - KutSocial';
    } elseif ($subUri === '/home') {
        $section = 'feed';
        $currentTimeline = 'home';
        $contentView = 'feed.php';
        $pageTitle = 'Inicio - KutSocial';
    } elseif ($subUri === '/catchup') {
        $section = 'catchup';
        $currentTimeline = 'catchup';
        $contentView = 'catchup.php';
        $pageTitle = 'Ponerse al día - KutSocial';
    } elseif ($subUri === '/local') {
        $section = 'feed';
        $currentTimeline = 'local';
        $contentView = 'feed.php';
        $pageTitle = 'Timeline Local - KutSocial';
    } elseif ($subUri === '/bookmarks') {
        $section = 'feed';
        $currentTimeline = 'bookmarks';
        $contentView = 'feed.php';
        $pageTitle = 'Marcadores - KutSocial';
    } elseif ($subUri === '/favourites' || $subUri === '/liked') {
        $section = 'feed';
        $currentTimeline = 'favourites';
        $contentView = 'feed.php';
        $pageTitle = 'Me gusta - KutSocial';
    } elseif ($subUri === '/explore') {
        $section = 'explore';
        $contentView = 'explore.php';
        $pageTitle = 'Explorar - KutSocial';
    } elseif ($subUri === '/mutes' || $subUri === '/blocks' || $subUri === '/followers' || $subUri === '/following') {
        $section = 'users-list';
        $contentView = 'users-list.php';
        $pageTitle = match($subUri) {
            '/mutes' => 'Silenciados - KutSocial',
            '/blocks' => 'Bloqueados - KutSocial',
            '/followers' => 'Seguidores - KutSocial',
            '/following' => 'Siguiendo - KutSocial',
            default => 'Usuarios - KutSocial'
        };
    } elseif ($subUri === '/direct') {
        $section = 'feed';
        $currentTimeline = 'direct';
        $contentView = 'feed.php';
        $pageTitle = 'Mensajes Privados - KutSocial';
    } elseif ($subUri === '/notifications') {
        $section = 'notifications';
        $contentView = 'notifications.php';
        $pageTitle = 'Notificaciones - KutSocial';
    } elseif ($subUri === '/lists') {
        $section = 'lists';
        $contentView = 'lists.php';
        $pageTitle = 'Listas - KutSocial';
    } elseif ($subUri === '/collections') {
        $section = 'collections';
        $contentView = 'collections.php';
        $pageTitle = 'Colecciones - KutSocial';
    } elseif ($subUri === '/followed-hashtags') {
        $section = 'followed-hashtags';
        $contentView = 'followed-hashtags.php';
        $pageTitle = 'Hashtags Seguidos - KutSocial';
    } elseif ($subUri === '/profile') {
        $section = 'profile';
        $contentView = 'profile.php';
        $pageTitle = 'Editar Perfil - KutSocial';
    } elseif ($subUri === '/users-list') {
        $section = 'users-list';
        $contentView = 'users-list.php';
        $pageTitle = 'Usuarios - KutSocial';
    } elseif ($subUri === '/search-results') {
        $section = 'search-results';
        $contentView = 'search-results.php';
        $pageTitle = 'Búsqueda - KutSocial';
    } elseif (str_starts_with($subUri, '/list_')) {
        $section = 'feed';
        $currentTimeline = substr($subUri, 1);
        $contentView = 'feed.php';
        $pageTitle = 'Lista - KutSocial';
    } elseif (str_starts_with($subUri, '/tag_')) {
        $section = 'feed';
        $currentTimeline = substr($subUri, 1);
        $contentView = 'feed.php';
        $pageTitle = '#' . substr($currentTimeline, 4) . ' - KutSocial';
    } elseif (preg_match('#^/@([^/]+)/(?:statuses/)?([0-9a-zA-Z]+)$#', $subUri, $tootMatch)) {
        $section = 'thread-view';
        $contentView = 'thread-view.php';
        $activeThreadId = $tootMatch[2];
        $pageTitle = 'Conversación - KutSocial';
    } elseif (str_contains($subUri, '/statuses/')) {
        $section = 'thread-view';
        $contentView = 'thread-view.php';
        $parts = explode('/', $subUri);
        $activeThreadId = end($parts);
        $pageTitle = 'Conversación - KutSocial';
    } elseif (str_starts_with($subUri, '/@')) {
        $section = 'profile-view';
        $contentView = 'profile-view.php';
        $usernameWithAt = substr($subUri, 2);
        if (str_starts_with($usernameWithAt, 'id-')) {
            $activeProfileViewId = (int)substr($usernameWithAt, 3);
        } else {
            $parts = explode('@', $usernameWithAt);
            $uname = $parts[0];
            $udomain = $parts[1] ?? null;
            if ($udomain) {
                $stmt = $db->prepare("SELECT id FROM accounts WHERE username = ? AND domain = ? LIMIT 1");
                $stmt->execute([$uname, $udomain]);
            } else {
                $stmt = $db->prepare("SELECT id FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') ORDER BY CASE WHEN password_hash IS NOT NULL AND password_hash != '' THEN 0 ELSE 1 END ASC, id ASC LIMIT 1");
                $stmt->execute([$uname]);
            }
            $activeProfileViewId = $stmt->fetchColumn() ?: null;
        }
        $pageTitle = '@' . $usernameWithAt . ' - KutSocial';
    }

    // La columna derecha se muestra en Inicio, Timeline local, Catchup, Federación pública, Notificaciones, Mensajes privados e Hilo de conversación
    $showRightSidebar = ($section === 'catchup') 
        || ($section === 'notifications') 
        || ($section === 'thread-view')
        || ($section === 'feed' && in_array($currentTimeline, ['home', 'local', 'public', 'catchup', 'direct']));

    $basePath = (str_starts_with($uri, '/p/') || $uri === '/p') ? '/p' : '';
    $enabledNavItems = \KutSocial\Controllers\AdminController::getEnabledNavItems();
    $stmtTheme = $db->prepare("SELECT value FROM options WHERE options.key = 'ui_theme' LIMIT 1");
    $stmtTheme->execute();
    $uiTheme = $stmtTheme->fetchColumn() ?: 'classic';
    if (!in_array($uiTheme, ['classic', 'mastodon'], true)) {
        $uiTheme = 'classic';
    }
    $path = __DIR__ . '/src/views/pages/layout.php';
    if (file_exists($path)) {
        ob_start();
        include $path;
        $html = ob_get_clean();

        $version = \KutSocial\Database::getVersion();
        
        $stmtGiphy = $db->prepare("SELECT value FROM options WHERE key = 'giphy_api_key' LIMIT 1");
        $stmtGiphy->execute();
        $giphyApiKey = $stmtGiphy->fetchColumn() ?: '';
        
        $currentLang = I18n::getLang();
        $i18nStrings = json_encode(I18n::getAll(), JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

        $currentUserData = json_encode($localUser ? [
            'id' => (string)$localUser['id'],
            'username' => $localUser['username'],
            'display_name' => $localUser['display_name'] ?: $localUser['username']
        ] : null, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

        $jsFlags = JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP;
        $jsLang = json_encode($currentLang, $jsFlags);
        $jsThreadId = $activeThreadId ? json_encode((string)$activeThreadId, $jsFlags) : 'null';
        $jsGiphyKey = json_encode($giphyApiKey, $jsFlags);

        $jsGlobals = "
    <script>
        window.KUTSOCIAL_BASE_PATH = '{$basePath}';
        window.KUTSOCIAL_LANG = {$jsLang};
        window.KUTSOCIAL_I18N = {$i18nStrings};
        window.KUTSOCIAL_VERSION = '{$version}';
        window.KUTSOCIAL_CURRENT_USER = {$currentUserData};
        window.KUTSOCIAL_ACTIVE_SECTION = " . json_encode($section, JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP) . ";
        window.KUTSOCIAL_CURRENT_TIMELINE = " . json_encode($currentTimeline, JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP) . ";
        window.KUTSOCIAL_ACTIVE_PROFILE_VIEW_ID = " . ($activeProfileViewId ? json_encode($activeProfileViewId, JSON_HEX_TAG | JSON_HEX_APOS | JSON_HEX_QUOT | JSON_HEX_AMP) : "null") . ";
        window.KUTSOCIAL_ACTIVE_THREAD_ID = {$jsThreadId};
        window.KUTSOCIAL_USER_LISTS = " . json_encode($userLists, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . ";
        window.KUTSOCIAL_USER_COLLECTIONS = " . json_encode($userCollections, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . ";
        window.KUTSOCIAL_USER_HASHTAGS = " . json_encode($userHashtags, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . ";
        window.KUTSOCIAL_SHOW_RIGHT_SIDEBAR = " . ($showRightSidebar ? 'true' : 'false') . ";
        window.GIPHY_API_KEY = {$jsGiphyKey};
    </script>
        ";
        $html = str_replace('<head>', "<head>\n" . $jsGlobals, $html);

        try {
            if (session_status() === PHP_SESSION_ACTIVE && isset($_SESSION['admin_account_id'])) {
                $adminId = (int)$_SESSION['admin_account_id'];
                $stmtAdmin = $db->prepare("SELECT id FROM accounts WHERE id = ? LIMIT 1");
                $stmtAdmin->execute([$adminId]);
                if ($stmtAdmin->fetch()) {
                    $autoToken = $_SESSION['kutsocial_auto_token'] ?? '';
                    $validAutoToken = false;
                    if ($autoToken !== '') {
                        $chkTok = $db->prepare("SELECT 1 FROM oauth_tokens WHERE token_hash = ? AND account_id = ? AND revoked_at IS NULL AND expires_at >= ? LIMIT 1");
                        $chkTok->execute([hash('sha256', $autoToken), $adminId, time()]);
                        $validAutoToken = (bool)$chkTok->fetchColumn();
                    }
                    if (!$validAutoToken) {
                        $autoToken = bin2hex(random_bytes(32));
                        $insTok = $db->prepare("INSERT INTO oauth_tokens (token_hash, client_id, account_id, scopes, expires_at) VALUES (?, NULL, ?, 'read write follow push', ?)");
                        $insTok->execute([hash('sha256', $autoToken), $adminId, time() + 86400]);
                        $_SESSION['kutsocial_auto_token'] = $autoToken;
                    }
                    $autoTokenJson = json_encode($autoToken, $jsFlags);
                    $html = str_replace('<head>', "<head>\n    <script>window.KUTSOCIAL_AUTO_TOKEN = {$autoTokenJson};</script>", $html);
                }
            }

            $stmt = $db->query("SELECT id, username, locked, display_name, indexable FROM accounts WHERE (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' AND username = 'iam' ORDER BY id ASC LIMIT 1");
            $owner = $stmt->fetch();
            if (!$owner) {
                $stmt = $db->query("SELECT id, username, locked, display_name, indexable FROM accounts WHERE (domain IS NULL OR domain = '') ORDER BY id ASC LIMIT 1");
                $owner = $stmt->fetch();
            }
            if ($owner) {
                if (isset($owner['indexable']) && !$owner['indexable']) {
                    $noindexTag = '<meta name="robots" content="noindex, nofollow">';
                    $html = str_replace('<head>', "<head>\n    " . $noindexTag, $html);
                }
                $ownerData = json_encode([
                    'id' => (string)$owner['id'],
                    'username' => $owner['username'],
                    'locked' => (bool)$owner['locked'],
                    'display_name' => $owner['display_name'] ?: $owner['username']
                ]);
                $html = str_replace('<head>', "<head>\n    <script>window.KUTSOCIAL_OWNER = {$ownerData};</script>", $html);
            }
        } catch (\Exception $e) {
            // Ignorar errores
        }
        Router::html($html);
    } else {
        Router::html("<h2>Vista independiente no encontrada.</h2>", 404);
    }
};

// --- Rutas de Mastodon API ---
$router->get('/.well-known/nodeinfo', [MastodonApiController::class, 'wellKnownNodeinfo']);
$router->get('/nodeinfo/2.0', [MastodonApiController::class, 'nodeinfo20']);
$router->get('/nodeinfo/2.0.json', [MastodonApiController::class, 'nodeinfo20']);
$router->get('/nodeinfo/2.1', [MastodonApiController::class, 'nodeinfo21']);
$router->get('/nodeinfo/2.1.json', [MastodonApiController::class, 'nodeinfo21']);
$router->get('/api/v1/instance', [MastodonApiController::class, 'getInstance']);
$router->get('/api/v1/instance/peers', [MastodonApiController::class, 'getPeers']);
$router->get('/api/v2/instance', [MastodonApiController::class, 'getInstanceV2']);
$router->get('/api/v1/custom_emojis', [MastodonApiController::class, 'getCustomEmojis']);
$router->post('/api/v1/apps', [MastodonApiController::class, 'createApp']);
$router->get('/oauth/authorize', [MastodonApiController::class, 'showAuthorize']);
$router->post('/oauth/authorize', [MastodonApiController::class, 'handleAuthorize']);
$router->post('/oauth/token', [MastodonApiController::class, 'postToken']);
$router->post('/oauth/revoke', [MastodonApiController::class, 'revokeToken']);
$router->get('/api/v1/accounts/verify_credentials', [MastodonApiController::class, 'verifyCredentials']);
$router->get('/api/v1/preferences', [MastodonApiController::class, 'getPreferences']);
$router->get('/api/v1/collections', [MastodonApiController::class, 'getCollections']);

// Perfil (Mastodon 4.6 plain text bio + accessibility)
$router->get('/api/v1/profile', [MastodonApiController::class, 'getProfile']);
$router->patch('/api/v1/profile', [MastodonApiController::class, 'patchProfile']);
$router->patch('/api/v1/accounts/update_credentials', [MastodonApiController::class, 'updateCredentials']);
$router->post('/api/v1/accounts/update_credentials', [MastodonApiController::class, 'updateCredentials']);
$router->get('/api/v1/accounts/relationships', [MastodonApiController::class, 'getRelationships']);
$router->get('/api/v1/relationships', [MastodonApiController::class, 'getRelationships']);
$router->get('/api/v1/accounts', [MastodonApiController::class, 'getAccounts']);
$router->get('/api/v1/accounts/lookup', [MastodonApiController::class, 'lookupAccount']);
$router->get('/api/v1/accounts/:id', [MastodonApiController::class, 'getAccountById']);
$router->get('/api/v1/accounts/:id/statuses', [MastodonApiController::class, 'getAccountStatuses']);
$router->post('/api/v1/accounts/:id/follow', [MastodonApiController::class, 'followAccount']);
$router->post('/api/v1/accounts/:id/unfollow', [MastodonApiController::class, 'unfollowAccount']);
$router->post('/api/v1/accounts/:id/exclusive_replies', [MastodonApiController::class, 'toggleExclusiveReplies']);
$router->get('/api/v1/accounts/:id/followers', [MastodonApiController::class, 'getFollowers']);
$router->get('/api/v1/accounts/:id/following', [MastodonApiController::class, 'getFollowing']);
$router->post('/api/v1/accounts/:id/remove_from_followers', [MastodonApiController::class, 'removeFromFollowers']);

// Moderación y Bloqueos
$router->post('/api/v1/accounts/:id/mute', [MastodonApiController::class, 'muteAccount']);
$router->post('/api/v1/accounts/:id/unmute', [MastodonApiController::class, 'unmuteAccount']);
$router->post('/api/v1/accounts/:id/block', [MastodonApiController::class, 'blockAccount']);
$router->post('/api/v1/accounts/:id/unblock', [MastodonApiController::class, 'unblockAccount']);
$router->get('/api/v1/mutes', [MastodonApiController::class, 'getMutedAccounts']);
$router->get('/api/v1/blocks', [MastodonApiController::class, 'getBlockedAccounts']);
$router->get('/api/v1/domain_blocks', [MastodonApiController::class, 'getDomainBlocks']);
$router->post('/api/v1/domain_blocks', [MastodonApiController::class, 'blockDomain']);
$router->delete('/api/v1/domain_blocks', [MastodonApiController::class, 'unblockDomain']);
$router->get('/api/v1/reports', [MastodonApiController::class, 'getReports']);
$router->post('/api/v1/reports', [MastodonApiController::class, 'createReport']);

// Solicitudes de seguimiento (Follow Requests)
$router->get('/api/v1/follow_requests', [MastodonApiController::class, 'getFollowRequests']);
$router->post('/api/v1/follow_requests/:id/authorize', [MastodonApiController::class, 'authorizeFollowRequest']);
$router->post('/api/v1/follow_requests/:id/reject', [MastodonApiController::class, 'rejectFollowRequest']);
$router->post('/api/v1/follows/resend_pending', [MastodonApiController::class, 'resendPendingFollows']);

// Marcadores (Bookmarks)
$router->get('/api/v1/bookmarks', [MastodonApiController::class, 'getBookmarks']);
$router->get('/api/v1/favourites', [MastodonApiController::class, 'getFavourites']);
$router->get('/api/proxy', [MastodonApiController::class, 'proxyMedia']);

// Conversaciones (Direct Messages / DMs)
$router->get('/api/v1/conversations', [MastodonApiController::class, 'getConversations']);
$router->post('/api/v1/conversations/:id/read', [MastodonApiController::class, 'readConversation']);
$router->delete('/api/v1/conversations/:id', [MastodonApiController::class, 'deleteConversation']);

// Notificaciones con fallback
$router->get('/api/v1/notifications', [MastodonApiController::class, 'getNotifications']);
$router->get('/api/v1/notifications/unread_count', [MastodonApiController::class, 'getNotificationsUnreadCount']);
$router->get('/api/v2/notifications/policy', [MastodonApiController::class, 'getNotificationsPolicy']);
$router->get('/api/v1/notifications/:id', [MastodonApiController::class, 'getNotification']);
$router->post('/api/v1/notifications/:id/dismiss', [MastodonApiController::class, 'dismissNotification']);
$router->post('/api/v1/notifications/clear', [MastodonApiController::class, 'clearNotifications']);

// Marcadores de lectura (Timeline Markers)
$router->get('/api/v1/markers', [MastodonApiController::class, 'getMarkers']);
$router->post('/api/v1/markers', [MastodonApiController::class, 'postMarkers']);

// Notificaciones Push (Web Push / VAPID)
$router->post('/api/v1/push/subscription', [MastodonApiController::class, 'createPushSubscription']);
$router->get('/api/v1/push/subscription', [MastodonApiController::class, 'getPushSubscription']);
$router->put('/api/v1/push/subscription', [MastodonApiController::class, 'updatePushSubscription']);
$router->delete('/api/v1/push/subscription', [MastodonApiController::class, 'deletePushSubscription']);


// Búsqueda (Search API v1 & v2)
$router->get('/api/v1/search', [MastodonApiController::class, 'search']);
$router->get('/api/v2/search', [MastodonApiController::class, 'search']);

// --- Rutas de ActivityPub ---
$router->get('/.well-known/webfinger', [ActivityPubController::class, 'webfinger']);
$router->get('/.well-known/host-meta', [ActivityPubController::class, 'hostMeta']);
$router->get('/users/:username', [ActivityPubController::class, 'getActor']);
$router->post('/users/:username/inbox', [ActivityPubController::class, 'postInbox']);
$router->post('/inbox', [ActivityPubController::class, 'postSharedInbox']);
$router->get('/users/:username/outbox', [ActivityPubController::class, 'getOutbox']);
$router->get('/users/:username/followers', [ActivityPubController::class, 'getFollowers']);
$router->get('/users/:username/following', [ActivityPubController::class, 'getFollowing']);
$router->get('/users/:username/statuses/:id', function($params) use ($renderPagesFrontend) {
    $accept = $_SERVER['HTTP_ACCEPT'] ?? '';
    if (str_contains($accept, 'application/activity+json') || str_contains($accept, 'application/ld+json')) {
        \KutSocial\Controllers\ActivityPubController::getStatus($params);
    } else {
        $renderPagesFrontend();
    }
});
$router->get('/@:username', function($params) use ($renderPagesFrontend) {
    $accept = $_SERVER['HTTP_ACCEPT'] ?? '';
    if (str_contains($accept, 'application/activity+json') || str_contains($accept, 'application/ld+json')) {
        \KutSocial\Controllers\ActivityPubController::getActor($params);
    } else {
        $renderPagesFrontend();
    }
});
$router->get('/@:username/:id', function($params) use ($renderPagesFrontend) {
    $accept = $_SERVER['HTTP_ACCEPT'] ?? '';
    if (str_contains($accept, 'application/activity+json') || str_contains($accept, 'application/ld+json')) {
        \KutSocial\Controllers\ActivityPubController::getStatus($params);
    } else {
        $renderPagesFrontend();
    }
});
$router->get('/@:username/statuses/:id', function($params) use ($renderPagesFrontend) {
    $accept = $_SERVER['HTTP_ACCEPT'] ?? '';
    if (str_contains($accept, 'application/activity+json') || str_contains($accept, 'application/ld+json')) {
        \KutSocial\Controllers\ActivityPubController::getStatus($params);
    } else {
        $renderPagesFrontend();
    }
});

// --- Timelines, Posting & Streaming REST APIs ---
$router->get('/api/v1/timelines/home', [MastodonApiController::class, 'getHomeTimeline']);
$router->get('/api/v1/timelines/catchup', [MastodonApiController::class, 'getCatchUpTimeline']);
$router->get('/api/v1/timelines/public', [MastodonApiController::class, 'getPublicTimeline']);
$router->post('/api/v1/statuses', [MastodonApiController::class, 'postStatus']);
$router->post('/api/v2/statuses', [MastodonApiController::class, 'postStatus']);
$router->get('/api/v1/statuses', [MastodonApiController::class, 'getMultipleStatuses']);
$router->get('/api/v1/statuses/resolve', [MastodonApiController::class, 'resolveStatusUrl']);
$router->get('/api/v1/statuses/:id', [MastodonApiController::class, 'getSingleStatus']);
$router->get('/api/v1/statuses/:id/source', [MastodonApiController::class, 'getStatusSource']);
$router->get('/api/v1/statuses/:id/context', [MastodonApiController::class, 'getStatusContext']);
$router->get('/api/v1/statuses/:id/history', [MastodonApiController::class, 'getStatusHistory']);
$router->get('/api/v1/statuses/:id/card', [MastodonApiController::class, 'getStatusCard']);
$router->put('/api/v1/statuses/:id', [MastodonApiController::class, 'updateStatus']);
$router->delete('/api/v1/statuses/:id', [MastodonApiController::class, 'deleteStatus']);
$router->post('/api/v1/statuses/:id/favourite', [MastodonApiController::class, 'favouriteStatus']);
$router->post('/api/v1/statuses/:id/unfavourite', [MastodonApiController::class, 'unfavouriteStatus']);
$router->post('/api/v1/statuses/:id/bookmark', [MastodonApiController::class, 'bookmarkStatus']);
$router->post('/api/v1/statuses/:id/unbookmark', [MastodonApiController::class, 'unbookmarkStatus']);
$router->post('/api/v1/statuses/:id/reblog', [MastodonApiController::class, 'reblogStatus']);
$router->post('/api/v1/statuses/:id/hydrate', [MastodonApiController::class, 'hydrateStatus']);
$router->post('/api/v1/statuses/:id/unreblog', [MastodonApiController::class, 'unreblogStatus']);
$router->post('/api/v1/statuses/:id/mute', [MastodonApiController::class, 'muteStatus']);
$router->post('/api/v1/statuses/:id/unmute', [MastodonApiController::class, 'unmuteStatus']);
$router->get('/api/v1/trends/tags', [MastodonApiController::class, 'getTrendingTags']);
$router->get('/api/v1/trends/statuses', [MastodonApiController::class, 'getTrendingStatuses']);
$router->get('/api/v1/trends/links', [MastodonApiController::class, 'getTrendingLinks']);
$router->get('/api/v1/directory', [MastodonApiController::class, 'getDirectory']);
$router->get('/api/v1/streaming', [MastodonApiController::class, 'getStreaming']);

// Carga Real de Multimedia (Mastodon compatible)
$router->post('/api/v1/media', [MastodonApiController::class, 'uploadMedia']);
$router->post('/api/v2/media', [MastodonApiController::class, 'uploadMedia']);
$router->put('/api/v1/media/:id', [MastodonApiController::class, 'updateMedia']);
$router->post('/api/v1/media/:id', [MastodonApiController::class, 'updateMedia']);

// Encuestas Reales (Mastodon compatible)
$router->post('/api/v1/polls/:id/votes', [MastodonApiController::class, 'votePoll']);
$router->get('/api/v1/polls/:id', [MastodonApiController::class, 'getPoll']);

// --- Listas (Lists) ---
$router->get('/api/v1/lists', [MastodonApiController::class, 'getLists']);
$router->post('/api/v1/lists', [MastodonApiController::class, 'createList']);
$router->get('/api/v1/lists/:id', [MastodonApiController::class, 'getList']);
$router->put('/api/v1/lists/:id', [MastodonApiController::class, 'updateList']);
$router->delete('/api/v1/lists/:id', [MastodonApiController::class, 'deleteList']);
$router->get('/api/v1/lists/:id/accounts', [MastodonApiController::class, 'getListAccounts']);
$router->post('/api/v1/lists/:id/accounts', [MastodonApiController::class, 'addAccountsToList']);
$router->delete('/api/v1/lists/:id/accounts', [MastodonApiController::class, 'removeAccountsFromList']);
$router->get('/api/v1/timelines/list/:id', [MastodonApiController::class, 'getListTimeline']);

// --- Colecciones (Collections) ---
$router->post('/api/v1/collections', [MastodonApiController::class, 'createCollection']);
$router->get('/api/v1/collections/:id', [MastodonApiController::class, 'getCollection']);
$router->patch('/api/v1/collections/:id', [MastodonApiController::class, 'updateCollection']);
$router->delete('/api/v1/collections/:id', [MastodonApiController::class, 'deleteCollection']);
$router->post('/api/v1/collections/:id/items', [MastodonApiController::class, 'addAccountsToCollection']);
$router->delete('/api/v1/collections/:id/items', [MastodonApiController::class, 'removeAccountsFromCollection']);

// --- Hashtags Seguidos (Followed Tags) ---
$router->get('/api/v1/followed_tags', [MastodonApiController::class, 'getFollowedTags']);
$router->post('/api/v1/tags/:name/follow', [MastodonApiController::class, 'followTag']);
$router->post('/api/v1/tags/:name/unfollow', [MastodonApiController::class, 'unfollowTag']);
$router->get('/api/v1/timelines/tag/:name', [MastodonApiController::class, 'getTagTimeline']);

// --- Importaciones y Exportaciones ---
$router->get('/api/v1/export/posts', [MastodonApiController::class, 'exportPosts']);
$router->get('/api/v1/export/follows', [MastodonApiController::class, 'exportFollows']);
$router->get('/api/v1/export/followers', [MastodonApiController::class, 'exportFollowers']);
$router->get('/api/v1/export/mutes', [MastodonApiController::class, 'exportMutes']);
$router->get('/api/v1/export/blocks', [MastodonApiController::class, 'exportBlocks']);
$router->get('/api/v1/export/domain_blocks', [MastodonApiController::class, 'exportDomainBlocks']);
$router->get('/api/v1/export/bookmarks', [MastodonApiController::class, 'exportBookmarks']);
$router->get('/api/v1/export/filters', [MastodonApiController::class, 'exportFilters']);
$router->get('/api/v1/export/lists', [MastodonApiController::class, 'exportLists']);
$router->post('/api/v1/import', [MastodonApiController::class, 'handleImport']);
$router->post('/api/v1/queue/process', [MastodonApiController::class, 'processQueue']);

// --- Cambio de Idioma ---
$router->get('/lang/:code', function($params) {
    $code = $params['code'] ?? 'es';
    \KutSocial\I18n::setLang($code);
    $referer = $_SERVER['HTTP_REFERER'] ?? '/';
    $refParts = parse_url($referer);
    $safeRedirect = '/';
    if (is_array($refParts)) {
        $refHost = $refParts['host'] ?? '';
        $curHost = $_SERVER['HTTP_HOST'] ?? '';
        if ($refHost === '' || strcasecmp($refHost, $curHost) === 0) {
            $safeRedirect = ($refParts['path'] ?? '/') . (isset($refParts['query']) ? '?' . $refParts['query'] : '');
        }
    }
    header("Location: " . $safeRedirect);
    exit;
});

// --- Cliente Web MPA (Páginas Independientes por defecto) ---
$router->get('/', $renderPagesFrontend);
$router->get('/public', $renderPagesFrontend);
$router->get('/home', $renderPagesFrontend);
$router->get('/catchup', $renderPagesFrontend);
$router->get('/local', $renderPagesFrontend);
$router->get('/bookmarks', $renderPagesFrontend);
$router->get('/favourites', $renderPagesFrontend);
$router->get('/liked', $renderPagesFrontend);
$router->get('/explore', $renderPagesFrontend);
$router->get('/mutes', $renderPagesFrontend);
$router->get('/blocks', $renderPagesFrontend);
$router->get('/followers', $renderPagesFrontend);
$router->get('/following', $renderPagesFrontend);
$router->get('/direct', $renderPagesFrontend);
$router->get('/notifications', $renderPagesFrontend);
$router->get('/lists', $renderPagesFrontend);
$router->get('/collections', $renderPagesFrontend);
$router->get('/followed-hashtags', $renderPagesFrontend);
$router->get('/profile', $renderPagesFrontend);
$router->get('/users-list', $renderPagesFrontend);
$router->get('/statuses/:id', $renderPagesFrontend);
$router->get('/list_:id', $renderPagesFrontend);
$router->get('/tag_:tag', $renderPagesFrontend);
$router->get('/search-results', $renderPagesFrontend);

// --- Rutas de compatibilidad (/p/...) ---
$router->get('/p', function() { header('Location: /public'); exit; });
$router->get('/p/public', $renderPagesFrontend);
$router->get('/p/home', $renderPagesFrontend);
$router->get('/p/catchup', $renderPagesFrontend);
$router->get('/p/local', $renderPagesFrontend);
$router->get('/p/bookmarks', $renderPagesFrontend);
$router->get('/p/direct', $renderPagesFrontend);
$router->get('/p/notifications', $renderPagesFrontend);
$router->get('/p/lists', $renderPagesFrontend);
$router->get('/p/collections', $renderPagesFrontend);
$router->get('/p/followed-hashtags', $renderPagesFrontend);
$router->get('/p/profile', $renderPagesFrontend);
$router->get('/p/users-list', $renderPagesFrontend);
$router->get('/p/@:username', $renderPagesFrontend);
$router->get('/p/@:username/:id', $renderPagesFrontend);
$router->get('/p/@:username/statuses/:id', $renderPagesFrontend);
$router->get('/p/list_:id', $renderPagesFrontend);
$router->get('/p/tag_:tag', $renderPagesFrontend);
$router->get('/p/search-results', $renderPagesFrontend);
$router->get('/p/statuses/:id', $renderPagesFrontend);
$router->get('/p/users/:username/statuses/:id', $renderPagesFrontend);


// --- Panel de Administración Centralizado ---
$router->get('/admin/login', [AdminController::class, 'showLogin']);
$router->post('/admin/login', [AdminController::class, 'handleLogin']);
$router->get('/admin/logout', [AdminController::class, 'handleLogout']);
$router->get('/admin/dashboard', [AdminController::class, 'showDashboard']);
$router->get('/admin/dashboard/:section', [AdminController::class, 'showDashboard']);
$router->post('/admin/settings', [AdminController::class, 'handleSettings']);
$router->post('/admin/security/password', [AdminController::class, 'handlePassword']);
$router->post('/admin/security/session_duration', [AdminController::class, 'handleSessionDuration']);
$router->post('/admin/security/2fa/setup', [AdminController::class, 'setup2FA']);
$router->post('/admin/security/2fa/verify', [AdminController::class, 'verify2FA']);
$router->post('/admin/security/2fa/disable', [AdminController::class, 'disable2FA']);
$router->post('/admin/moderation/block', [AdminController::class, 'addBlock']);
$router->post('/admin/moderation/unblock', [AdminController::class, 'removeBlock']);
$router->post('/admin/moderation/report/resolve', [AdminController::class, 'resolveReport']);
$router->post('/admin/moderation/report/delete', [AdminController::class, 'deleteReport']);
$router->post('/admin/relays', [AdminController::class, 'addRelay']);
$router->post('/admin/relays/delete', [AdminController::class, 'removeRelay']);

// Gestión de usuarios y mantenimiento
$router->post('/admin/users/create', [AdminController::class, 'createUser']);
$router->post('/admin/users/delete', [AdminController::class, 'deleteUser']);
$router->post('/admin/users/role', [AdminController::class, 'changeUserRole']);
$router->post('/admin/maintenance/clean', [AdminController::class, 'runMaintenanceClean']);
$router->post('/admin/update/action', [AdminController::class, 'handleUpdateAction']);
$router->post('/admin/backups/create-db', [AdminController::class, 'createDbBackup']);
$router->post('/admin/backups/create-full', [AdminController::class, 'createFullBackup']);
$router->get('/admin/backups/download', [AdminController::class, 'downloadBackup']);
$router->post('/admin/backups/delete', [AdminController::class, 'deleteBackup']);

// Redirigir la antigua ruta del actualizador al dashboard
$router->get('/admin/update', function() {
    header("Location: /admin/dashboard");
    exit;
});
$router->post('/admin/update', [AdminController::class, 'handleUpdate']);

// 5. Despachar rutas
$router->dispatch();
