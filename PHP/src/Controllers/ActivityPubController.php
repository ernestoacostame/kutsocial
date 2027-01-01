<?php
namespace KutSocial\Controllers;

use KutSocial\Database;
use KutSocial\Router;
use PDO;
use Exception;

class ActivityPubController {
    /**
     * Endpoint GET /.well-known/host-meta
     */
    public static function hostMeta(): void {
        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        
        header('Content-Type: application/xrd+xml; charset=utf-8');
        echo <<<XML
<?xml version="1.0" encoding="UTF-8"?>
<XRD xmlns="http://docs.oasis-open.org/ns/xri/xrd-1.0">
  <Link rel="lrdd" type="application/xrd+xml" template="$proto://$domain/.well-known/webfinger?resource={uri}"/>
</XRD>
XML;
        exit;
    }

    /**
     * Endpoint Webfinger: /.well-known/webfinger
     */
    public static function webfinger(): void {
        $resource = $_GET['resource'] ?? '';
        if (empty($resource)) {
            Router::json(['error' => 'Parámetro resource faltante'], 400);
        }

        // Formato esperado: acct:username@domain
        if (!preg_match('/^acct:([^@]+)@(.+)$/', $resource, $matches)) {
            Router::json(['error' => 'Formato de recurso no soportado'], 400);
        }

        $username = strtolower($matches[1]);
        $domain = strtolower($matches[2]);

        $expectedDomain = explode(':', $_SERVER['HTTP_HOST'] ?? 'localhost')[0];
        if ($domain !== strtolower($expectedDomain)) {
            Router::json(['error' => 'Dominio no gestionado por este servidor'], 404);
        }

        $db = Database::connect();
        $stmt = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmt->execute([$username]);
        $account = $stmt->fetch();

        if (!$account) {
            Router::json(['error' => 'Cuenta no encontrada'], 404);
        }

        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $actorUrl = "$proto://$expectedDomain/users/$username";

        Router::json([
            'subject' => "acct:$username@$expectedDomain",
            'aliases' => [$actorUrl],
            'links' => [
                [
                    'rel' => 'self',
                    'type' => 'application/activity+json',
                    'href' => $actorUrl
                ],
                [
                    'rel' => 'http://webfinger.net/rel/profile-page',
                    'type' => 'text/html',
                    'href' => "$proto://$expectedDomain/@$username"
                ]
            ]
        ], 200);
    }

    public static function makeActorArray(array $account): array {
        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $actorUrl = "$proto://$domain/users/{$account['username']}";

        $avatarUrl = null;
        if (!empty($account['avatar'])) {
            $avatarUrl = str_starts_with($account['avatar'], 'http') 
                ? $account['avatar'] 
                : "$proto://$domain" . $account['avatar'];
        } else {
            $avatarUrl = "$proto://$domain/assets/default-avatar.png";
        }

        $headerUrl = null;
        if (!empty($account['header'])) {
            $headerUrl = str_starts_with($account['header'], 'http') 
                ? $account['header'] 
                : "$proto://$domain" . $account['header'];
        } else {
            $headerUrl = "$proto://$domain/assets/default-header.png";
        }

        $response = [
            '@context' => [
                'https://www.w3.org/ns/activitystreams',
                'https://w3id.org/security/v1',
                [
                    'PropertyValue' => 'schema:PropertyValue',
                    'value' => 'schema:value',
                    'toot' => 'http://joinmastodon.org/ns#',
                    'schema' => 'http://schema.org#'
                ]
            ],
            'id' => $actorUrl,
            'type' => 'Person',
            'preferredUsername' => $account['username'],
            'name' => $account['display_name'] ?: $account['username'],
            'summary' => $account['note'] ?: '',
            'url' => "$proto://$domain/@" . $account['username'],
            'inbox' => "$actorUrl/inbox",
            'outbox' => "$actorUrl/outbox",
            'followers' => "$actorUrl/followers",
            'following' => "$actorUrl/following",
            'manuallyApprovesFollowers' => (bool)($account['locked'] ?? 0),
            'publicKey' => [
                'id' => "$actorUrl#main-key",
                'owner' => $actorUrl,
                'publicKeyPem' => $account['public_key']
            ]
        ];

        if (!empty($account['also_known_as'])) {
            $aliases = array_values(array_filter(array_map('trim', explode("\n", str_replace(["\r", ","], "\n", $account['also_known_as'])))));
            if (!empty($aliases)) {
                $response['alsoKnownAs'] = $aliases;
            }
        }

        if ($avatarUrl) {
            $avatarPath = parse_url($avatarUrl, PHP_URL_PATH) ?? '';
            $ext = strtolower(pathinfo($avatarPath, PATHINFO_EXTENSION));
            if ($ext === 'jpg' || $ext === 'jpeg') {
                $mediaType = 'image/jpeg';
            } elseif ($ext === 'svg') {
                $mediaType = 'image/svg+xml';
            } else {
                $mediaType = 'image/' . ($ext ?: 'jpeg');
            }
            $response['icon'] = [
                'type' => 'Image',
                'mediaType' => $mediaType,
                'url' => $avatarUrl
            ];
        }

        if ($headerUrl) {
            $headerPath = parse_url($headerUrl, PHP_URL_PATH) ?? '';
            $ext = strtolower(pathinfo($headerPath, PATHINFO_EXTENSION));
            if ($ext === 'jpg' || $ext === 'jpeg') {
                $mediaType = 'image/jpeg';
            } elseif ($ext === 'svg') {
                $mediaType = 'image/svg+xml';
            } else {
                $mediaType = 'image/' . ($ext ?: 'jpeg');
            }
            $response['image'] = [
                'type' => 'Image',
                'mediaType' => $mediaType,
                'url' => $headerUrl
            ];
        }

        if (!empty($account['fields'])) {
            $fieldsList = json_decode($account['fields'], true);
            if (is_array($fieldsList)) {
                $attachments = [];
                foreach ($fieldsList as $f) {
                    $val = $f['value'] ?? '';
                    if (filter_var($val, FILTER_VALIDATE_URL)) {
                        $label = preg_replace('/^https?:\/\/(www\.)?/', '', $val);
                        $val = sprintf('<a href="%s" rel="me nofollow noopener noreferrer" target="_blank">%s</a>', $val, $label);
                    }
                    $attachments[] = [
                        'type' => 'PropertyValue',
                        'name' => $f['name'] ?? '',
                        'value' => $val
                    ];
                }
                if (!empty($attachments)) {
                    $response['attachment'] = $attachments;
                }
            }
        }

        $response['endpoints'] = [
            'sharedInbox' => "$proto://$domain/inbox"
        ];

        return $response;
    }

    /**
     * Endpoint de Actor: /users/{username}
     */
    public static function getActor(array $params): void {
        $username = $params['username'] ?? '';
        $db = Database::connect();
        $stmt = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmt->execute([$username]);
        $account = $stmt->fetch();

        if (!$account) {
            Router::json(['error' => 'Actor no encontrado'], 404);
        }

        $actorArray = self::makeActorArray($account);

        header('Content-Type: application/activity+json; charset=utf-8');
        echo json_encode($actorArray, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
        exit;
    }

    /**
     * Endpoint de Shared Inbox: /inbox (Recibir actividades remotas para el servidor)
     */
    public static function postSharedInbox(): void {
        $db = Database::connect();
        $stmtOwner = $db->query("SELECT * FROM accounts WHERE (domain IS NULL OR domain = '') AND username = 'iam' LIMIT 1");
        $localAccount = $stmtOwner->fetch();
        if (!$localAccount) {
            $stmtOwner = $db->query("SELECT * FROM accounts WHERE (domain IS NULL OR domain = '') ORDER BY id ASC LIMIT 1");
            $localAccount = $stmtOwner->fetch();
        }
        if (!$localAccount) {
            self::log("postSharedInbox: No se encontró cuenta local configurada");
            Router::json(['error' => 'No hay cuenta local configurada'], 404);
        }
        self::postInbox(['username' => $localAccount['username']]);
    }

    /**
     * Endpoint de Inbox: /users/{username}/inbox (Recibir actividades remotas)
     */
    public static function postInbox(array $params): void {
        try {
            $username = $params['username'] ?? '';
            self::log("postInbox: Solicitud recibida para el actor local '$username'");
            
            $db = Database::connect();
            $stmt = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
            $stmt->execute([$username]);
            $account = $stmt->fetch();

            if (!$account) {
                self::log("postInbox: Actor local '$username' no encontrado");
                Router::json(['error' => 'Actor local no encontrado'], 404);
            }

            $body = file_get_contents('php://input');
            $activity = json_decode($body, true);

            if (!$activity) {
                self::log("postInbox: JSON inválido recibido en el body");
                Router::json(['error' => 'JSON inválido'], 400);
            }

            self::log("postInbox: Actividad recibida de tipo '" . ($activity['type'] ?? 'unknown') . "'");

            // Verificar firma HTTP
            $sigOk = self::verifyHttpSignature($body, $activity);
            if (!$sigOk) {
                // Reintento una sola vez con la clave del actor refrescada (posible rotación de clave)
                $sigOk = self::retryVerifyWithFreshKey($body, $activity);
            }
            if (!$sigOk) {
                self::log("postInbox: Error de verificación de firma HTTP para el actor local '$username'");
                Router::json(['error' => 'Firma HTTP inválida'], 401);
            }

            $type = $activity['type'] ?? '';

            switch ($type) {
                case 'Follow':
                    self::log("postInbox: Procesando actividad de Follow");
                    self::handleFollow($account, $activity);
                    break;
                case 'Undo':
                    self::log("postInbox: Procesando actividad de Undo");
                    self::handleUndo($account, $activity);
                    break;
                case 'Accept':
                    self::log("postInbox: Procesando actividad de Accept");
                    self::handleAccept($account, $activity);
                    break;
                case 'Create':
                    self::log("postInbox: Procesando actividad de Create");
                    self::handleCreate($account, $activity);
                    break;
                case 'Update':
                    self::log("postInbox: Procesando actividad de Update");
                    self::handleUpdate($account, $activity);
                    break;
                case 'Like':
                    self::log("postInbox: Procesando actividad de Like");
                    self::handleLike($account, $activity);
                    break;
                case 'Announce':
                    self::log("postInbox: Procesando actividad de Announce");
                    self::handleAnnounce($account, $activity);
                    break;
                case 'Move':
                    self::log("postInbox: Procesando actividad de Move");
                    self::handleMove($account, $activity);
                    break;
                case 'Delete':
                    self::log("postInbox: Procesando actividad de Delete");
                    self::handleDelete($account, $activity);
                    break;
                default:
                    self::log("postInbox: Actividad de tipo '$type' no soportada, se responde 202");
                    break;
            }

            http_response_code(202);
            exit;
        } catch (\Throwable $e) {
            self::log("postInbox ERROR FATAL: " . $e->getMessage() . " en " . $e->getFile() . ":" . $e->getLine() . "\n" . $e->getTraceAsString());
            Router::json(['error' => 'Error interno procesando bandeja de entrada: ' . $e->getMessage()], 500);
        }
    }

    /**
     * Procesa actividades Delete de ActivityPub (borrado de notas/posts o actores remotos).
     */
    private static function handleDelete(array $localAccount, array $activity): void {
        $object = $activity['object'] ?? null;
        $targetUri = '';
        if (is_array($object)) {
            $targetUri = $object['id'] ?? ($object['url'] ?? '');
        } elseif (is_string($object)) {
            $targetUri = $object;
        }

        if (empty($targetUri)) {
            self::log("handleDelete: Actividad Delete con objeto vacío");
            return;
        }

        $actorUrl = $activity['actor'] ?? '';
        if (is_array($actorUrl)) {
            $actorUrl = $actorUrl['id'] ?? '';
        }

        self::log("handleDelete: Solicitud de borrado para '$targetUri' por actor '$actorUrl'");
        $db = Database::connect();

        // 1. Si el objeto a borrar es una cuenta/actor remota
        if ($targetUri === $actorUrl) {
            $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
            if ($remoteAccount) {
                $stmtDel = $db->prepare("DELETE FROM accounts WHERE id = ?");
                $stmtDel->execute([$remoteAccount['id']]);
                self::log("handleDelete: Cuenta remota ID {$remoteAccount['id']} eliminada por actividad Delete");
            }
            return;
        }

        // 2. Buscar publicaciones en la base de datos local por su URI o contenido
        $cleanTarget = rtrim($targetUri, '/');
        $stmtFind = $db->prepare("SELECT id, account_id, uri FROM statuses WHERE uri = ? OR uri = ?");
        $stmtFind->execute([$targetUri, $cleanTarget]);
        $matchingStatuses = $stmtFind->fetchAll();

        if (empty($matchingStatuses)) {
            self::log("handleDelete: Publicación '$targetUri' no encontrada en DB local (quizá ya fue eliminada)");
            return;
        }

        $remoteAccount = !empty($actorUrl) ? self::getOrRegisterRemoteActor($actorUrl) : null;

        foreach ($matchingStatuses as $status) {
            // 3. Verificar estrictamente que el actor que envía el Delete sea el autor
            if (!$remoteAccount || (int)$status['account_id'] !== (int)$remoteAccount['id']) {
                self::log("handleDelete: Rechazado borrado de status {$status['id']} porque el actor '$actorUrl' no es su autor");
                continue;
            }

            $statusId = (int)$status['id'];

            // 4. Eliminar reblogs asociados a este post
            $stmtDelReblogs = $db->prepare("DELETE FROM statuses WHERE reblog_of_id = ?");
            $stmtDelReblogs->execute([$statusId]);

            // 5. Eliminar favoritos y notificaciones asociadas
            $stmtDelFavs = $db->prepare("DELETE FROM favourites WHERE status_id = ?");
            $stmtDelFavs->execute([$statusId]);

            $stmtDelNotifs = $db->prepare("DELETE FROM notifications WHERE status_id = ?");
            $stmtDelNotifs->execute([$statusId]);

            // 6. Eliminar el post principal
            $stmtDelStatus = $db->prepare("DELETE FROM statuses WHERE id = ?");
            $stmtDelStatus->execute([$statusId]);

            // 7. Decrementar contador de posts de la cuenta
            $db->prepare("UPDATE accounts SET statuses_count = MAX(0, statuses_count - 1) WHERE id = ?")
               ->execute([$status['account_id']]);

            self::log("handleDelete: Publicación ID $statusId (URI '{$status['uri']}') eliminada exitosamente del Fediverso");
        }
    }

    private static function handleMove(array $localAccount, array $activity): void {
        $oldActorUrl = $activity['actor'] ?? $activity['object'] ?? '';
        $targetActorUrl = $activity['target'] ?? '';
        
        if (empty($oldActorUrl) || empty($targetActorUrl)) {
            self::log("handleMove: Actividad Move con actor o target vacío");
            return;
        }

        self::log("handleMove: Procesando migración de '$oldActorUrl' hacia '$targetActorUrl'");
        $db = Database::connect();

        $oldAccount = self::getOrRegisterRemoteActor($oldActorUrl);
        $newAccount = self::getOrRegisterRemoteActor($targetActorUrl);

        if (!$oldAccount || !$newAccount) {
            self::log("handleMove: No se pudo resolver la cuenta antigua o la nueva");
            return;
        }

        // 1. Si nosotros seguíamos a la cuenta vieja, seguir a la nueva
        $stmtFollowing = $db->prepare("SELECT id FROM follows WHERE account_id = ? AND target_account_id = ? LIMIT 1");
        $stmtFollowing->execute([$localAccount['id'], $oldAccount['id']]);
        if ($stmtFollowing->fetchColumn()) {
            $del = $db->prepare("DELETE FROM follows WHERE account_id = ? AND target_account_id = ?");
            $del->execute([$localAccount['id'], $oldAccount['id']]);

            $stmtNewFollow = $db->prepare(Database::insertIgnoreSql('follows', 'account_id, target_account_id, status', "?, ?, 'pending'"));
            $stmtNewFollow->execute([$localAccount['id'], $newAccount['id']]);

            if (!empty($newAccount['inbox_url'])) {
                $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
                $domainName = $_SERVER['HTTP_HOST'] ?? 'localhost';
                $localActorUrl = "$proto://$domainName/users/{$localAccount['username']}";
                $remoteActorUrl = $newAccount['url'] ?? "$proto://{$newAccount['domain']}/users/{$newAccount['username']}";
                $followId = $localActorUrl . '/activities/follow-' . bin2hex(random_bytes(8));

                $followActivity = [
                    '@context' => 'https://www.w3.org/ns/activitystreams',
                    'id' => $followId,
                    'type' => 'Follow',
                    'actor' => $localActorUrl,
                    'object' => $remoteActorUrl
                ];
                \KutSocial\Queue::enqueue('Follow', $followActivity, $newAccount['inbox_url']);
                \KutSocial\Queue::triggerAsync($domainName);
            }
            self::log("handleMove: Seguimiento migrado a la nueva cuenta '{$newAccount['username']}@{$newAccount['domain']}'");
        }

        // 2. Si la cuenta vieja nos seguía, actualizar el seguidor a la nueva cuenta
        $stmtFollower = $db->prepare("SELECT id FROM follows WHERE account_id = ? AND target_account_id = ? LIMIT 1");
        $stmtFollower->execute([$oldAccount['id'], $localAccount['id']]);
        if ($stmtFollower->fetchColumn()) {
            $upd = $db->prepare("UPDATE follows SET account_id = ? WHERE account_id = ? AND target_account_id = ?");
            $upd->execute([$newAccount['id'], $oldAccount['id'], $localAccount['id']]);
            self::log("handleMove: Seguidor actualizado de cuenta vieja a nueva");
        }
    }

    private static function handleAccept(array $localAccount, array $activity): void {
        $object = $activity['object'] ?? [];
        $type = $object['type'] ?? '';
        
        if ($type === 'Follow') {
            $actorUrl = $activity['actor'] ?? ''; // El actor remoto que nos aceptó
            if (empty($actorUrl)) return;
            
            $db = Database::connect();
            $host = parse_url($actorUrl, PHP_URL_HOST);
            $pathParts = explode('/', trim(parse_url($actorUrl, PHP_URL_PATH) ?? '', '/'));
            $username = end($pathParts);
            // Limpiar prefijo @ si existe (algunas instancias usan /@username)
            $username = ltrim($username, '@');
            
            // Buscar por username y domain exacto
            $stmt = $db->prepare("SELECT id FROM accounts WHERE username = ? AND domain = ? LIMIT 1");
            $stmt->execute([$username, $host]);
            $remoteAccount = $stmt->fetch();
            
            // Fallback: buscar case-insensitive
            if (!$remoteAccount) {
                $stmt2 = $db->prepare("SELECT id FROM accounts WHERE LOWER(username) = LOWER(?) AND domain = ? LIMIT 1");
                $stmt2->execute([$username, $host]);
                $remoteAccount = $stmt2->fetch();
            }

            // Fallback: buscar por URL del inbox
            if (!$remoteAccount) {
                $stmt3 = $db->prepare("SELECT id FROM accounts WHERE inbox_url LIKE ? AND domain = ? LIMIT 1");
                $stmt3->execute(['%' . $host . '%', $host]);
                $remoteAccount = $stmt3->fetch();
                if ($remoteAccount) {
                    self::log("handleAccept: Encontrado actor remoto por inbox_url fallback");
                }
            }
            
            if ($remoteAccount) {
                $upd = $db->prepare("UPDATE follows SET status = 'accepted' WHERE account_id = ? AND target_account_id = ?");
                $upd->execute([$localAccount['id'], $remoteAccount['id']]);
                self::log("handleAccept: Seguimiento de local ID {$localAccount['id']} -> remoto ID {$remoteAccount['id']} marcado como aceptado");
            } else {
                self::log("handleAccept: No se encontró cuenta remota para actor '$actorUrl' (username='$username', host='$host')");
            }
        }
    }

    private static function determineVisibility(array $object): string {
        $to = isset($object['to']) ? (is_array($object['to']) ? $object['to'] : [$object['to']]) : [];
        $cc = isset($object['cc']) ? (is_array($object['cc']) ? $object['cc'] : [$object['cc']]) : [];

        $allRecipients = array_merge($to, $cc);

        $hasPublic = false;
        $hasFollowers = false;

        foreach ($allRecipients as $recipient) {
            if ($recipient === 'https://www.w3.org/ns/activitystreams#Public' || $recipient === 'as:Public') {
                $hasPublic = true;
            }
            if (is_string($recipient) && str_ends_with($recipient, '/followers')) {
                $hasFollowers = true;
            }
        }

        $toPublic = false;
        foreach ($to as $r) {
            if ($r === 'https://www.w3.org/ns/activitystreams#Public' || $r === 'as:Public') {
                $toPublic = true;
                break;
            }
        }

        if ($toPublic) {
            return 'public';
        }

        $ccPublic = false;
        foreach ($cc as $r) {
            if ($r === 'https://www.w3.org/ns/activitystreams#Public' || $r === 'as:Public') {
                $ccPublic = true;
                break;
            }
        }

        if ($ccPublic) {
            return 'unlisted';
        }

        if ($hasFollowers) {
            return 'private';
        }

        return 'direct';
    }

    private static function handleCreate(array $localAccount, array $activity): void {
        $object = $activity['object'] ?? [];
        if (empty($object)) {
            self::log("handleCreate: Objeto de actividad vacío");
            return;
        }

        // Si el objeto es una URI, dereferenciarlo vía GET
        if (is_string($object)) {
            self::log("handleCreate: Objeto es una URI ('$object'), resolviendo vía GET...");
            $objectJson = self::executeSignedGet($object);
            if ($objectJson) {
                $decoded = json_decode($objectJson, true);
                if (is_array($decoded)) {
                    $object = $decoded;
                }
            }
        }

        if (!is_array($object)) {
            self::log("handleCreate: Objeto de actividad no es un array válido");
            return;
        }

        $type = $object['type'] ?? '';
        $supportedTypes = ['Note', 'Question', 'Audio', 'Article', 'Page', 'Video', 'Document', 'Event'];
        if (!in_array($type, $supportedTypes)) {
            self::log("handleCreate: Tipo de objeto '$type' no soportado en Create");
            return;
        }

        $actorUrl = $activity['actor'] ?? '';
        if (empty($actorUrl)) {
            self::log("handleCreate: Falta el actor de la actividad");
            return;
        }

        // Obtener o registrar el actor remoto
        $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
        if (!$remoteAccount) {
            self::log("handleCreate: No se pudo resolver o registrar el actor remoto: $actorUrl");
            return;
        }

        $db = Database::connect();

        $uri = $object['id'] ?? '';
        if (empty($uri)) {
            self::log("handleCreate: Falta el ID/URI del objeto");
            return;
        }

        // Verificar si la publicación ya existe en nuestra base de datos local
        $rawDate = $object['published'] ?? $object['publishedAt'] ?? $object['datePublished'] ?? $object['pubDate'] ?? $object['startTime'] ?? ($activity['published'] ?? null);
        if (empty($rawDate) && !empty($object['attachment'])) {
            $attList = (is_array($object['attachment']) && !isset($object['attachment'][0])) ? [$object['attachment']] : $object['attachment'];
            if (is_array($attList)) {
                foreach ($attList as $att) {
                    if (is_array($att) && (!empty($att['published']) || !empty($att['datePublished']) || !empty($att['pubDate']))) {
                        $rawDate = $att['published'] ?? $att['datePublished'] ?? $att['pubDate'];
                        break;
                    }
                }
            }
        }

        $stmtCheck = $db->prepare("SELECT id FROM statuses WHERE uri = ? LIMIT 1");
        $stmtCheck->execute([$uri]);
        $existingStatusId = $stmtCheck->fetchColumn();
        if ($existingStatusId) {
            if (!empty($rawDate) && ($ts = strtotime($rawDate)) !== false) {
                $stmtUpdateDate = $db->prepare("UPDATE statuses SET created_at = ? WHERE id = ?");
                $stmtUpdateDate->execute([gmdate('Y-m-d H:i:s', $ts), (int)$existingStatusId]);
            }
            self::log("handleCreate: Publicación '$uri' ya existe en DB local. Sincronizada fecha original si aplica.");
            return;
        }

        $content = self::extractObjectContent($object);

        $createdAt = $rawDate ?? date('c');

        // Determinar visibilidad usando el helper determineVisibility
        $visibility = self::determineVisibility($object);

        // Procesar adjuntos (media) con detección correcta de tipo
        $attachments = [];
        if (!empty($object['attachment'])) {
            $rawAttachments = $object['attachment'];
            if (isset($rawAttachments['type']) || isset($rawAttachments['url']) || isset($rawAttachments['href'])) {
                $rawAttachments = [$rawAttachments];
            }
            if (is_array($rawAttachments)) {
                foreach ($rawAttachments as $att) {
                    if (!is_array($att)) continue;
                    $attType = $att['type'] ?? '';
                    if ($attType === 'Document' || $attType === 'Image' || $attType === 'Video' || $attType === 'Audio') {
                        $url = '';
                        if (isset($att['url'])) {
                            if (is_string($att['url'])) {
                                $url = $att['url'];
                            } elseif (is_array($att['url'])) {
                                if (isset($att['url']['href'])) {
                                    $url = $att['url']['href'];
                                } else {
                                    foreach ($att['url'] as $subUrl) {
                                        if (is_array($subUrl) && isset($subUrl['href'])) {
                                            $url = $subUrl['href'];
                                            break;
                                        } elseif (is_string($subUrl)) {
                                            $url = $subUrl;
                                            break;
                                        }
                                    }
                                }
                            }
                        } elseif (isset($att['href']) && is_string($att['href'])) {
                            $url = $att['href'];
                        }

                        if (empty($url)) {
                            continue;
                        }

                        $description = $att['name'] ?? $att['summary'] ?? $att['description'] ?? '';

                        // Detectar tipo de media correctamente
                        $mimeType = $att['mediaType'] ?? $att['mimeType'] ?? '';
                        if (!empty($mimeType)) {
                            $mediaApiType = \KutSocial\Controllers\MastodonApiController::detectMediaType($mimeType);
                        } else {
                            $mediaApiType = \KutSocial\Controllers\MastodonApiController::detectMediaTypeFromUrl($url);
                        }
                        if ($attType === 'Audio') {
                            $mediaApiType = 'audio';
                        }
                        if ($mediaApiType === 'unknown') {
                            continue;
                        }

                        // Para videos o audio, intentar obtener preview_url
                        $previewUrl = $url;
                        if ($mediaApiType === 'video' || $mediaApiType === 'audio') {
                            $previewUrl = $att['icon']['url'] ?? $att['preview_url'] ?? $url;
                        }

                        $attachments[] = [
                            'id' => bin2hex(random_bytes(6)),
                            'type' => $mediaApiType,
                            'url' => $url,
                            'preview_url' => $previewUrl,
                            'remote_url' => $url,
                            'description' => $description,
                            'blurhash' => $att['blurhash'] ?? null,
                            'meta' => null
                        ];
                    }
                }
            }
        }

        // Si el objeto es Audio (o podcast) y no tiene adjuntos, extraer la URL de audio de 'url'
        if ($type === 'Audio' && empty($attachments) && !empty($object['url'])) {
            $audioUrl = '';
            if (is_string($object['url'])) {
                $audioUrl = $object['url'];
            } elseif (is_array($object['url'])) {
                $audioUrl = $object['url']['href'] ?? (isset($object['url'][0]) && is_string($object['url'][0]) ? $object['url'][0] : '');
            }
            if (!empty($audioUrl)) {
                $attachments[] = [
                    'id' => bin2hex(random_bytes(6)),
                    'type' => 'audio',
                    'url' => $audioUrl,
                    'preview_url' => $audioUrl,
                    'remote_url' => $audioUrl,
                    'description' => $object['name'] ?? '',
                    'blurhash' => null,
                    'meta' => null
                ];
            }
        }

        $mediaJson = !empty($attachments) ? json_encode($attachments, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) : null;

        // Extraer emojis personalizados del campo tag
        $emojis = [];
        if (!empty($object['tag'])) {
            $rawTags = $object['tag'];
            if (isset($rawTags['type']) || isset($rawTags['name'])) {
                $rawTags = [$rawTags];
            }
            if (is_array($rawTags)) {
                foreach ($rawTags as $tag) {
                    if (!is_array($tag)) continue;
                    $tagType = $tag['type'] ?? '';
                    if ($tagType === 'Emoji') {
                        $shortcode = trim($tag['name'] ?? '', ':');
                        $emojiUrl = '';
                        if (!empty($tag['icon'])) {
                            if (is_string($tag['icon'])) {
                                $emojiUrl = $tag['icon'];
                            } elseif (is_array($tag['icon'])) {
                                $emojiUrl = $tag['icon']['url'] ?? '';
                            }
                        }
                        if (!empty($shortcode) && !empty($emojiUrl)) {
                            $emojis[] = [
                                'shortcode' => $shortcode,
                                'url' => $emojiUrl,
                                'static_url' => $emojiUrl,
                                'visible_in_picker' => false,
                                'category' => ''
                            ];
                        }
                    }
                }
            }
        }
        $emojisJson = !empty($emojis) ? json_encode($emojis, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) : null;

        // Procesar in_reply_to_id
        $inReplyToUri = $object['inReplyTo'] ?? null;
        if (is_array($inReplyToUri)) {
            $inReplyToUri = $inReplyToUri['id'] ?? $inReplyToUri[0] ?? null;
        }
        if (!is_string($inReplyToUri) || empty($inReplyToUri)) {
            $inReplyToUri = null;
        }

        $inReplyToId = null;
        $inReplyToAccountId = null;
        if ($inReplyToUri) {
            $stmtReply = $db->prepare("SELECT id, account_id FROM statuses WHERE uri = ? LIMIT 1");
            $stmtReply->execute([$inReplyToUri]);
            $parentRow = $stmtReply->fetch();
            if ($parentRow) {
                $inReplyToId = $parentRow['id'];
                $inReplyToAccountId = $parentRow['account_id'];
            } else {
                // Si el autor de esta respuesta es seguido por usuarios locales pero todos tienen activada la opción
                // 'only_replies_to_me' (ej. bots de alt-text o bots de transcripción) y la respuesta no menciona
                // a ningún usuario local, evitar descargar y registrar el toot padre de terceros en la BD local.
                $skipFetchRemote = false;
                try {
                    $stmtFollowSettings = $db->prepare("
                        SELECT f.only_replies_to_me 
                        FROM follows f 
                        JOIN accounts a ON f.account_id = a.id
                        WHERE f.target_account_id = ? AND (a.domain IS NULL OR a.domain = '')
                    ");
                    $stmtFollowSettings->execute([$remoteAccount['id']]);
                    $fSettings = $stmtFollowSettings->fetchAll(\PDO::FETCH_COLUMN);
                    if (!empty($fSettings) && !in_array(0, array_map('intval', $fSettings), true)) {
                        $stmtLocalUsers = $db->query("SELECT username FROM accounts WHERE domain IS NULL OR domain = ''");
                        $localUsernames = $stmtLocalUsers->fetchAll(\PDO::FETCH_COLUMN);
                        $mentionsLocal = false;
                        $contentLower = strtolower($content);
                        foreach ($localUsernames as $lUser) {
                            if (str_contains($contentLower, '@' . strtolower($lUser))) {
                                $mentionsLocal = true;
                                break;
                            }
                        }
                        if (!$mentionsLocal) {
                            $skipFetchRemote = true;
                            self::log("handleCreate: Omitiendo descarga de inReplyTo '$inReplyToUri' porque el autor tiene only_replies_to_me activado y no menciona usuarios locales");
                        }
                    }
                } catch (\Throwable $e) {}

                if (!$skipFetchRemote) {
                    try {
                        $inReplyToId = self::fetchAndRegisterRemoteStatus($inReplyToUri);
                        if ($inReplyToId) {
                            $inReplyToAccountId = $db->query("SELECT account_id FROM statuses WHERE id = " . (int)$inReplyToId)->fetchColumn() ?: null;
                        }
                    } catch (\Throwable $e) {
                        self::log("handleCreate: no se pudo pre-resolver inReplyTo '$inReplyToUri': " . $e->getMessage());
                    }
                }
            }
        }

        $quoteUrl = self::extractQuoteUrl($object);
        $reblogOfId = null;
        if ($quoteUrl) {
            try {
                $reblogOfId = self::fetchAndRegisterRemoteStatus($quoteUrl);
            } catch (\Throwable $e) {}
        }

        $stmtIns = $db->prepare("
            INSERT INTO statuses (account_id, uri, content, visibility, created_at, media_attachments, in_reply_to_id, in_reply_to_url, in_reply_to_account_id, emojis, reblog_of_id)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ");
        $stmtIns->execute([
            $remoteAccount['id'],
            $uri,
            $content,
            $visibility,
            gmdate('Y-m-d H:i:s', strtotime($createdAt)),
            $mediaJson,
            $inReplyToId,
            $inReplyToUri,
            $inReplyToAccountId,
            $emojisJson,
            $reblogOfId
        ]);

        $newStatusId = Database::lastInsertId($db, 'statuses');
        \KutSocial\NotificationHelper::fetchAndSaveLinkCard($newStatusId, $content);
        \KutSocial\NotificationHelper::notifyMentionOrReply($newStatusId);
        self::maybeAutoBoost($localAccount, $remoteAccount, (int)$newStatusId, $uri, $visibility, $inReplyToUri);

        self::log("handleCreate: Publicación remota '$uri' guardada exitosamente con visibilidad '$visibility'" . ($emojisJson ? " con " . count($emojis) . " emojis" : ""));
    }

    /**
     * Auto-retoot (Announce) de publicaciones públicas entrantes de cuentas configuradas.
     */
    private static function maybeAutoBoost(
        array $localAccount,
        array $remoteAccount,
        int $statusId,
        string $statusUri,
        string $visibility,
        ?string $inReplyToUri
    ): void {
        if ($statusId <= 0 || $statusUri === '' || $visibility !== 'public' || !empty($inReplyToUri)) {
            return;
        }
        $remoteUser = strtolower(ltrim(trim((string)($remoteAccount['username'] ?? '')), '@'));
        $remoteDomain = strtolower(trim((string)($remoteAccount['domain'] ?? '')));
        if ($remoteUser === '' || $remoteDomain === '') {
            return;
        }

        try {
            $db = Database::connect();
            $stmtOpt = $db->prepare("SELECT value FROM options WHERE options.key = 'auto_boost_accounts' LIMIT 1");
            $stmtOpt->execute();
            $rawList = (string)($stmtOpt->fetchColumn() ?: '');
            if (trim($rawList) === '') {
                return;
            }

            $senderHandle = $remoteUser . '@' . $remoteDomain;
            $tokens = preg_split('/[\s,;]+/', $rawList, -1, PREG_SPLIT_NO_EMPTY) ?: [];
            $matched = false;
            foreach ($tokens as $tok) {
                $norm = strtolower(ltrim(trim($tok), '@'));
                if ($norm === $senderHandle) {
                    $matched = true;
                    break;
                }
            }
            if (!$matched) {
                return;
            }

            $stmtTarget = $db->prepare("SELECT value FROM options WHERE options.key = 'auto_boost_target' LIMIT 1");
            $stmtTarget->execute();
            $targetName = trim((string)($stmtTarget->fetchColumn() ?: ''));
            $booster = $localAccount;
            if ($targetName !== '') {
                $cleanTarget = ltrim($targetName, '@');
                $atPos = strpos($cleanTarget, '@');
                if ($atPos !== false) {
                    $cleanTarget = substr($cleanTarget, 0, $atPos);
                }
                $stmtAcc = $db->prepare("SELECT * FROM accounts WHERE LOWER(username) = LOWER(?) AND (domain IS NULL OR domain = '') LIMIT 1");
                $stmtAcc->execute([$cleanTarget]);
                $found = $stmtAcc->fetch();
                if ($found) {
                    $booster = $found;
                }
            }
            if (empty($booster['id']) || empty($booster['username'])) {
                return;
            }

            $stmtChk = $db->prepare("SELECT id FROM statuses WHERE account_id = ? AND reblog_of_id = ? AND content = '' LIMIT 1");
            $stmtChk->execute([$booster['id'], $statusId]);
            if ($stmtChk->fetchColumn()) {
                return;
            }

            $proto = 'https';
            if (isset($_SERVER['HTTP_X_FORWARDED_PROTO'])) {
                $proto = $_SERVER['HTTP_X_FORWARDED_PROTO'] === 'http' ? 'http' : 'https';
            } elseif (empty($_SERVER['HTTPS']) || $_SERVER['HTTPS'] === 'off') {
                $proto = 'http';
            }
            $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            $announceUri = "$proto://$domain/users/{$booster['username']}/statuses/" . bin2hex(random_bytes(8));
            $actorUrl = "$proto://$domain/users/{$booster['username']}";

            $stmtIns = $db->prepare("
                INSERT INTO statuses (account_id, uri, content, visibility, reblog_of_id, created_at)
                VALUES (?, ?, '', 'public', ?, ?)
            ");
            $stmtIns->execute([$booster['id'], $announceUri, $statusId, Database::nowUtc()]);

            \KutSocial\NotificationHelper::notifyReblog($statusId, (int)$booster['id']);

            $announceActivity = [
                '@context' => 'https://www.w3.org/ns/activitystreams',
                'id' => $announceUri,
                'type' => 'Announce',
                'actor' => $actorUrl,
                'published' => gmdate('c'),
                'to' => ['https://www.w3.org/ns/activitystreams#Public'],
                'cc' => ["$actorUrl/followers"],
                'object' => $statusUri,
            ];
            $inboxes = [];
            if (!empty($remoteAccount['inbox_url'])) {
                $inboxes[$remoteAccount['inbox_url']] = true;
            }
            $stmtFoll = $db->prepare("
                SELECT DISTINCT a.inbox_url AS target_inbox
                FROM follows f
                JOIN accounts a ON f.account_id = a.id
                WHERE f.target_account_id = ? AND f.status = 'accepted'
                  AND a.domain IS NOT NULL AND a.domain != ''
                  AND a.inbox_url IS NOT NULL AND a.inbox_url != ''
            ");
            $stmtFoll->execute([$booster['id']]);
            foreach ($stmtFoll->fetchAll(\PDO::FETCH_COLUMN) as $fInbox) {
                $inboxes[$fInbox] = true;
            }
            foreach (array_keys($inboxes) as $targetInbox) {
                \KutSocial\Queue::enqueue('Announce', $announceActivity, $targetInbox);
            }
            if (!empty($inboxes)) {
                \KutSocial\Queue::triggerAsync($domain);
            }
            self::log("maybeAutoBoost: @{$booster['username']} hizo retoot de @$senderHandle (status $statusId)");
        } catch (\Throwable $e) {
            self::log("maybeAutoBoost error: " . $e->getMessage());
        }
    }

    /**
     * Endpoint de Outbox: /users/{username}/outbox
     */
    public static function getOutbox(array $params): void {
        $username = $params['username'] ?? '';
        $db = Database::connect();
        $stmt = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmt->execute([$username]);
        $account = $stmt->fetch();

        if (!$account) {
            Router::json(['error' => 'Actor no encontrado'], 404);
            return;
        }

        $proto = 'http';
        if ((!empty($_SERVER['HTTPS']) && $_SERVER['HTTPS'] !== 'off')
            || (isset($_SERVER['HTTP_X_FORWARDED_PROTO']) && $_SERVER['HTTP_X_FORWARDED_PROTO'] === 'https')) {
            $proto = 'https';
        }
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $actorUrl = "$proto://$domain/users/$username";
        $outboxUrl = "$actorUrl/outbox";

        $countStmt = $db->prepare("SELECT COUNT(*) FROM statuses WHERE account_id = ? AND visibility IN ('public', 'unlisted')");
        $countStmt->execute([$account['id']]);
        $totalItems = (int)$countStmt->fetchColumn();

        $isPage = isset($_GET['page']) && ($_GET['page'] === 'true' || $_GET['page'] === '1');
        $maxId = isset($_GET['max_id']) && is_numeric($_GET['max_id']) ? (int)$_GET['max_id'] : null;
        $minId = isset($_GET['min_id']) && is_numeric($_GET['min_id']) ? (int)$_GET['min_id'] : null;

        if (!$isPage && $maxId === null && $minId === null) {
            header('Content-Type: application/activity+json; charset=utf-8');
            echo json_encode([
                '@context' => 'https://www.w3.org/ns/activitystreams',
                'id' => $outboxUrl,
                'type' => 'OrderedCollection',
                'totalItems' => $totalItems,
                'first' => "$outboxUrl?page=true",
                'last' => "$outboxUrl?min_id=0&page=true",
            ], JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
            exit;
        }

        $limit = 40;
        if ($maxId !== null) {
            $statusStmt = $db->prepare("
                SELECT * FROM statuses
                WHERE account_id = ? AND visibility IN ('public', 'unlisted') AND id < ?
                ORDER BY id DESC LIMIT $limit
            ");
            $statusStmt->execute([$account['id'], $maxId]);
            $statuses = $statusStmt->fetchAll();
        } elseif ($minId !== null) {
            $statusStmt = $db->prepare("
                SELECT * FROM statuses
                WHERE account_id = ? AND visibility IN ('public', 'unlisted') AND id > ?
                ORDER BY id ASC LIMIT $limit
            ");
            $statusStmt->execute([$account['id'], $minId]);
            $statuses = array_reverse($statusStmt->fetchAll());
        } else {
            $statusStmt = $db->prepare("
                SELECT * FROM statuses
                WHERE account_id = ? AND visibility IN ('public', 'unlisted')
                ORDER BY id DESC LIMIT $limit
            ");
            $statusStmt->execute([$account['id']]);
            $statuses = $statusStmt->fetchAll();
        }

        $stmtUriById = $db->prepare("SELECT uri FROM statuses WHERE id = ? LIMIT 1");
        $items = [];
        foreach ($statuses as $status) {
            $visibility = $status['visibility'] ?? 'public';
            $to = [];
            $cc = [];
            if ($visibility === 'public') {
                $to[] = 'https://www.w3.org/ns/activitystreams#Public';
                $cc[] = "$actorUrl/followers";
            } else { // unlisted
                $to[] = "$actorUrl/followers";
                $cc[] = 'https://www.w3.org/ns/activitystreams#Public';
            }

            $published = date('c', strtotime($status['created_at']));
            $rawContent = (string)($status['content'] ?? '');

            // Pure boost/reblog -> Announce activity
            if (!empty($status['reblog_of_id']) && trim(strip_tags($rawContent)) === '') {
                $stmtUriById->execute([$status['reblog_of_id']]);
                $targetUri = $stmtUriById->fetchColumn();
                if ($targetUri) {
                    $items[] = [
                        'id' => $status['uri'] . '/activity',
                        'type' => 'Announce',
                        'actor' => $actorUrl,
                        'published' => $published,
                        'to' => $to,
                        'cc' => $cc,
                        'object' => $targetUri,
                    ];
                    continue;
                }
            }

            $htmlContent = \KutSocial\Controllers\MastodonApiController::formatLocalContentToHtml($rawContent, $domain, $db, $proto);
            $objectNote = [
                'id' => $status['uri'],
                'type' => 'Note',
                'attributedTo' => $actorUrl,
                'url' => $status['uri'],
                'content' => $htmlContent,
                'published' => $published,
                'to' => $to,
                'cc' => $cc,
                'sensitive' => !empty($status['spoiler_text']),
            ];

            if (!empty($status['spoiler_text'])) {
                $objectNote['summary'] = $status['spoiler_text'];
            }

            if (!empty($status['in_reply_to_url'])) {
                $objectNote['inReplyTo'] = $status['in_reply_to_url'];
            } elseif (!empty($status['in_reply_to_id'])) {
                $stmtUriById->execute([$status['in_reply_to_id']]);
                $replyUri = $stmtUriById->fetchColumn();
                if ($replyUri) {
                    $objectNote['inReplyTo'] = $replyUri;
                }
            }

            $apTags = \KutSocial\Controllers\MastodonApiController::extractActivityPubTagsFromRawContent($rawContent, $domain, $db, $proto);
            if (!empty($apTags)) {
                $objectNote['tag'] = $apTags;
            }

            if (!empty($status['reblog_of_id'])) {
                $stmtUriById->execute([$status['reblog_of_id']]);
                $quoteUri = $stmtUriById->fetchColumn();
                if ($quoteUri) {
                    $objectNote['quoteUrl'] = $quoteUri;
                }
            }

            if (!empty($status['media_attachments'])) {
                $dbMedia = json_decode($status['media_attachments'], true);
                if (is_array($dbMedia)) {
                    $attachmentsList = [];
                    foreach ($dbMedia as $att) {
                        $attachmentsList[] = [
                            'type' => 'Document',
                            'mediaType' => self::getMimeTypeFromUrl($att['url']),
                            'url' => $att['url'],
                            'name' => !empty($att['description']) ? $att['description'] : null
                        ];
                    }
                    if (!empty($attachmentsList)) {
                        $objectNote['attachment'] = $attachmentsList;
                    }
                }
            }

            $items[] = [
                'id' => $status['uri'] . '/activity',
                'type' => 'Create',
                'actor' => $actorUrl,
                'published' => $published,
                'to' => $to,
                'cc' => $cc,
                'object' => $objectNote
            ];
        }

        $pageId = "$outboxUrl?page=true";
        if ($maxId !== null) $pageId = "$outboxUrl?max_id=$maxId&page=true";
        elseif ($minId !== null) $pageId = "$outboxUrl?min_id=$minId&page=true";

        $pagePayload = [
            '@context' => 'https://www.w3.org/ns/activitystreams',
            'id' => $pageId,
            'type' => 'OrderedCollectionPage',
            'partOf' => $outboxUrl,
            'orderedItems' => $items,
        ];

        if (!empty($statuses)) {
            $firstId = (int)$statuses[0]['id'];
            $lastId = (int)$statuses[count($statuses) - 1]['id'];
            $pagePayload['prev'] = "$outboxUrl?min_id=$firstId&page=true";
            if (count($statuses) === $limit) {
                $pagePayload['next'] = "$outboxUrl?max_id=$lastId&page=true";
            }
        }

        header('Content-Type: application/activity+json; charset=utf-8');
        echo json_encode($pagePayload, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
        exit;
    }

    // --- Lógica interna ---

    private static function handleFollow(array $localAccount, array $activity): void {
        $actorUrl = $activity['actor'] ?? '';
        if (empty($actorUrl)) {
            self::log("handleFollow: URL del actor remoto vacía en la actividad");
            return;
        }

        $db = Database::connect();

        // 1. Obtener o registrar actor remoto en nuestra DB
        self::log("handleFollow: Resolviendo o registrando actor remoto '$actorUrl'");
        $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
        if (!$remoteAccount) {
            self::log("handleFollow: No se pudo resolver o registrar el actor remoto '$actorUrl'");
            return;
        }

        // Validar si el actor o su dominio están bloqueados
        $tUsername = strtolower($remoteAccount['username']);
        $tDomain = $remoteAccount['domain'] ? strtolower($remoteAccount['domain']) : '';
        $tAcct = $tDomain ? $tUsername . '@' . $tDomain : $tUsername;

        $stmtB = $db->prepare("SELECT 1 FROM moderation_blocks WHERE (type = 'account' AND (LOWER(target) = ? OR LOWER(target) = ?)) OR (type = 'domain' AND LOWER(target) = ?) LIMIT 1");
        $stmtB->execute([$tUsername, $tAcct, $tDomain]);
        if ($stmtB->fetchColumn()) {
            self::log("handleFollow: Actor '$tAcct' o su dominio '$tDomain' están bloqueados. Enviando Reject.");

            $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
            $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            $localActorUrl = "$proto://$domain/users/{$localAccount['username']}";

            $rejectActivity = [
                '@context' => 'https://www.w3.org/ns/activitystreams',
                'id' => $localActorUrl . '/activities/reject-' . bin2hex(random_bytes(8)),
                'type' => 'Reject',
                'actor' => $localActorUrl,
                'object' => $activity
            ];

            if (!empty($remoteAccount['inbox_url'])) {
                \KutSocial\Queue::enqueue('Reject', $rejectActivity, $remoteAccount['inbox_url']);
                \KutSocial\Queue::triggerAsync($domain);
            }
            return;
        }

        // 2. Guardar relación en la tabla follows (respetando si la cuenta está cerrada/locked)
        $status = ($localAccount['locked'] ?? 0) ? 'pending' : 'accepted';
        self::log("handleFollow: Guardando relación follows en la DB con estado '$status' (remoto ID {$remoteAccount['id']} -> local ID {$localAccount['id']})");
        $stmtExistFollow = $db->prepare("SELECT id FROM follows WHERE account_id = ? AND target_account_id = ? LIMIT 1");
        $stmtExistFollow->execute([$remoteAccount['id'], $localAccount['id']]);
        $existingFollowId = $stmtExistFollow->fetchColumn();
        if ($existingFollowId) {
            $stmt = $db->prepare("UPDATE follows SET uri = ?, status = ? WHERE id = ?");
            $stmt->execute([$activity['id'] ?? null, $status, $existingFollowId]);
        } else {
            $stmt = $db->prepare("INSERT INTO follows (account_id, target_account_id, uri, status, created_at) VALUES (?, ?, ?, ?, ?)");
            $stmt->execute([$remoteAccount['id'], $localAccount['id'], $activity['id'] ?? null, $status, Database::nowUtc()]);
        }

        // Disparar notificación por correo
        if ($status === 'accepted') {
            \KutSocial\NotificationHelper::notifyFollow((int)$localAccount['id'], (int)$remoteAccount['id']);
        }

        // 3. Responder con un Accept encolado si el estado es accepted
        if ($status === 'accepted') {
            $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
            $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            $localActorUrl = "$proto://$domain/users/{$localAccount['username']}";

            $acceptActivity = [
                '@context' => 'https://www.w3.org/ns/activitystreams',
                'id' => $localActorUrl . '/activities/accept-' . bin2hex(random_bytes(8)),
                'type' => 'Accept',
                'actor' => $localActorUrl,
                'object' => $activity
            ];

            if (!empty($remoteAccount['inbox_url'])) {
                self::log("handleFollow: Encolando actividad Accept para el inbox '{$remoteAccount['inbox_url']}'");
                \KutSocial\Queue::enqueue('Accept', $acceptActivity, $remoteAccount['inbox_url']);
                // Disparar procesamiento asíncrono
                \KutSocial\Queue::triggerAsync($domain);
            } else {
                self::log("handleFollow: No se pudo encolar Accept porque inbox_url está vacía para el actor remoto");
            }
        } else {
            self::log("handleFollow: Seguimiento pendiente de aprobación manual, no se envía Accept");
        }
    }

    private static function handleUndo(array $localAccount, array $activity): void {
        $object = $activity['object'] ?? [];
        $type = $object['type'] ?? '';

        if ($type === 'Follow') {
            $actorUrl = $activity['actor'] ?? '';
            self::log("handleUndo: Deshaciendo seguimiento del actor remoto '$actorUrl'");
            $db = Database::connect();
            
            $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
            if ($remoteAccount) {
                $del = $db->prepare("DELETE FROM follows WHERE account_id = ? AND target_account_id = ?");
                $del->execute([$remoteAccount['id'], $localAccount['id']]);
                self::log("handleUndo: Relación de seguimiento eliminada exitosamente");
            }
        } elseif ($type === 'Like') {
            $actorUrl = $activity['actor'] ?? '';
            $objectUrl = $object['object'] ?? '';
            if ($actorUrl && $objectUrl) {
                $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
                if ($remoteAccount) {
                    $db = Database::connect();
                    $stmt = $db->prepare("SELECT id FROM statuses WHERE uri = ? LIMIT 1");
                    $stmt->execute([$objectUrl]);
                    $statusId = $stmt->fetchColumn();
                    if ($statusId) {
                        $del = $db->prepare("DELETE FROM favourites WHERE account_id = ? AND status_id = ?");
                        $del->execute([$remoteAccount['id'], $statusId]);
                        self::log("handleUndo: Like del actor remoto '{$remoteAccount['username']}' eliminado del post {$statusId}");
                    }
                }
            }
        } elseif ($type === 'Announce') {
            $actorUrl = $activity['actor'] ?? '';
            $objectUrl = $object['object'] ?? '';
            if ($actorUrl && $objectUrl) {
                $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
                if ($remoteAccount) {
                    $db = Database::connect();
                    $stmt = $db->prepare("SELECT id FROM statuses WHERE uri = ? LIMIT 1");
                    $stmt->execute([$objectUrl]);
                    $statusId = $stmt->fetchColumn();
                    if ($statusId) {
                        $del = $db->prepare("DELETE FROM statuses WHERE account_id = ? AND reblog_of_id = ? AND content = ''");
                        $del->execute([$remoteAccount['id'], $statusId]);
                        self::log("handleUndo: Announce del actor remoto '{$remoteAccount['username']}' eliminado del post {$statusId}");
                    }
                }
            }
        }
    }

    public static function getOrRegisterRemoteActor(string $actorUrl, bool $forceRefresh = false): ?array {
        $db = Database::connect();

        $parsed = parse_url($actorUrl);
        $host = strtolower($parsed['host'] ?? '');
        $path = $parsed['path'] ?? '';
        $pathParts = array_values(array_filter(explode('/', $path)));
        $usernameCandidate = !empty($pathParts) ? end($pathParts) : 'actor';
        if (is_string($usernameCandidate)) {
            $usernameCandidate = ltrim($usernameCandidate, "@");
            if (str_contains($usernameCandidate, '#')) {
                $usernameCandidate = explode('#', $usernameCandidate)[0];
            }
        } else {
            $usernameCandidate = 'actor';
        }

        // Si el actor pertenece al servidor local, NUNCA registrarlo como remoto ni crear duplicados
        $serverHost = strtolower(explode(':', $_SERVER['HTTP_HOST'] ?? 'localhost')[0]);
        if (empty($host) || $host === $serverHost || $host === 'localhost') {
            $stmtLocal = $db->prepare("SELECT * FROM accounts WHERE LOWER(username) = LOWER(?) AND (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' LIMIT 1");
            $stmtLocal->execute([$usernameCandidate]);
            $localAcc = $stmtLocal->fetch();
            if ($localAcc) {
                return $localAcc;
            }
        }

        // Buscar por URL (que almacena el actorUrl) o inbox_url o (username y dominio) o cuenta local
        $stmt = $db->prepare("
            SELECT * FROM accounts 
            WHERE (username = ? AND domain = ?) 
               OR (LOWER(username) = LOWER(?) AND (domain IS NULL OR domain = '') AND password_hash IS NOT NULL)
               OR url = ? 
               OR inbox_url = ? 
               OR inbox_url = ?
            LIMIT 1
        ");
        $stmt->execute([
            $usernameCandidate,
            $host,
            $usernameCandidate,
            $actorUrl,
            $actorUrl . '/inbox',
            $actorUrl
        ]);
        $account = $stmt->fetch();

        if ($account) {
            $lastUpdated = strtotime($account['updated_at'] ?? '2000-01-01');
            $freshWindow = $forceRefresh ? 60 : 21600; // forzar refresco, pero no más de 1 vez por minuto por actor
            if (time() - $lastUpdated < $freshWindow) {
                self::log("getOrRegisterRemoteActor: Actor remoto '{$account['username']}@$host' ya existe en DB local y está fresco");
                return $account;
            }
            self::log("getOrRegisterRemoteActor: Actor remoto '{$account['username']}@$host' ya existe en DB local pero necesita actualización");
        }

        // Si no existe o está desactualizado, debemos resolver el actor para obtener su inbox, public_key y estadísticas
        self::log("getOrRegisterRemoteActor: Resolviendo actor remoto vía petición HTTP: $actorUrl");
        try {
            $resp = self::executeSignedGet($actorUrl);
            if ($resp === false || !$resp) {
                self::log("getOrRegisterRemoteActor: Falló la petición HTTP para $actorUrl");
                return $account ?: null;
            }

            $json = json_decode($resp, true);
            if (!is_array($json)) {
                self::log("getOrRegisterRemoteActor: JSON inválido devuelto por el actor remoto: " . substr($resp, 0, 200));
                return $account ?: null;
            }

            $preferredUsername = $json['preferredUsername'] ?? $usernameCandidate;
            $displayName = $json['name'] ?? $preferredUsername;
            $note = \KutSocial\SecurityHelper::sanitizeRemoteHtml((string)($json['summary'] ?? ''));
            $inbox = $json['inbox'] ?? '';

            $publicKeyPem = '';
            if (!empty($json['publicKey'])) {
                if (is_array($json['publicKey'])) {
                    $publicKeyPem = $json['publicKey']['publicKeyPem'] ?? '';
                } elseif (is_string($json['publicKey'])) {
                    $publicKeyPem = self::fetchRemotePublicKey($json['publicKey']) ?? '';
                }
            }
            if (empty($publicKeyPem) && !empty($json['publicKeyPem']) && is_string($json['publicKeyPem'])) {
                $publicKeyPem = $json['publicKeyPem'];
            }

            if (empty($publicKeyPem)) {
                self::log("getOrRegisterRemoteActor: Clave pública ausente en el JSON del actor remoto");
                return $account ?: null;
            }

            // Extraer avatar e header (icon y image) del JSON del actor remoto
            $avatar = '';
            if (!empty($json['icon'])) {
                if (is_string($json['icon'])) {
                    $avatar = $json['icon'];
                } elseif (is_array($json['icon'])) {
                    $avatar = $json['icon']['url'] ?? '';
                }
            }
            $header = '';
            if (!empty($json['image'])) {
                if (is_string($json['image'])) {
                    $header = $json['image'];
                } elseif (is_array($json['image'])) {
                    $header = $json['image']['url'] ?? '';
                }
            }

            // Obtener estadísticas del Fediverso (Seguidores, Siguiendo, Outbox/Toots)
            $followersCount = self::getCollectionCount($json['followers'] ?? null);
            $followingCount = self::getCollectionCount($json['following'] ?? null);
            $statusesCount = self::getCollectionCount($json['outbox'] ?? null);

            // Extraer URL canónica del perfil
            $profileUrl = $json['url'] ?? '';
            if (is_array($profileUrl)) {
                // Algunos actores devuelven un array de URLs
                $profileUrl = $profileUrl[0] ?? '';
                if (is_array($profileUrl)) {
                    $profileUrl = $profileUrl['href'] ?? '';
                }
            }

            // Extraer campos de perfil (attachment con type PropertyValue)
            $fields = [];
            if (!empty($json['attachment'])) {
                $attList = is_array($json['attachment']) ? $json['attachment'] : [];
                if (isset($attList['type'])) {
                    $attList = [$attList];
                }
                foreach ($attList as $attachment) {
                    if (!is_array($attachment)) continue;
                    $attType = $attachment['type'] ?? '';
                    if ($attType === 'PropertyValue') {
                        $fields[] = [
                            'name' => strip_tags((string)($attachment['name'] ?? '')),
                            'value' => \KutSocial\SecurityHelper::sanitizeRemoteHtml((string)($attachment['value'] ?? '')),
                            'verified_at' => null
                        ];
                    }
                }
            }
            $fieldsJson = !empty($fields) ? json_encode($fields, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) : null;

            // Extraer emojis personalizados del perfil (tag con type Emoji)
            $emojis = [];
            if (!empty($json['tag'])) {
                $tagList = is_array($json['tag']) ? $json['tag'] : [];
                if (isset($tagList['type'])) {
                    $tagList = [$tagList];
                }
                foreach ($tagList as $tag) {
                    if (!is_array($tag)) continue;
                    $tagType = $tag['type'] ?? '';
                    if ($tagType === 'Emoji') {
                        $shortcode = trim($tag['name'] ?? '', ':');
                        $emojiUrl = '';
                        if (!empty($tag['icon'])) {
                            if (is_string($tag['icon'])) {
                                $emojiUrl = $tag['icon'];
                            } elseif (is_array($tag['icon'])) {
                                $emojiUrl = $tag['icon']['url'] ?? '';
                            }
                        }
                        if (!empty($shortcode) && !empty($emojiUrl)) {
                            $emojis[] = [
                                'shortcode' => $shortcode,
                                'url' => $emojiUrl,
                                'static_url' => $emojiUrl,
                                'visible_in_picker' => false,
                                'category' => ''
                            ];
                        }
                    }
                }
            }
            $emojisJson = !empty($emojis) ? json_encode($emojis, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) : null;

            if ($account) {
                // Actualizar cuenta existente
                $upd = $db->prepare("
                    UPDATE accounts 
                    SET username = ?, display_name = ?, note = ?, avatar = ?, header = ?, inbox_url = ?, public_key = ?, 
                        followers_count = ?, following_count = ?, statuses_count = ?, 
                        fields = ?, url = ?, emojis = ?,
                        updated_at = ?
                    WHERE id = ?
                ");
                $upd->execute([$preferredUsername, $displayName, $note, $avatar, $header, $inbox, $publicKeyPem, $followersCount, $followingCount, $statusesCount, $fieldsJson, $actorUrl, $emojisJson, Database::nowUtc(), $account['id']]);
                self::log("getOrRegisterRemoteActor: Actor remoto id={$account['id']} '$preferredUsername@$host' actualizado");
            } else {
                // Insertar nueva cuenta
                $now = Database::nowUtc();
                $ins = $db->prepare("
                    INSERT INTO accounts (username, domain, display_name, note, avatar, header, inbox_url, public_key, followers_count, following_count, statuses_count, fields, url, emojis, created_at, updated_at)
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                ");
                $ins->execute([$preferredUsername, $host, $displayName, $note, $avatar, $header, $inbox, $publicKeyPem, $followersCount, $followingCount, $statusesCount, $fieldsJson, $actorUrl, $emojisJson, $now, $now]);
                $newId = Database::lastInsertId($db, 'accounts');
                self::log("getOrRegisterRemoteActor: Actor remoto registrado con ID local $newId");
            }

            // Recargar registro
            $stmtReload = $db->prepare("SELECT * FROM accounts WHERE id = ? LIMIT 1");
            $stmtReload->execute([$account ? $account['id'] : $newId]);
            return $stmtReload->fetch();
        } catch (\Throwable $e) {
            self::log("getOrRegisterRemoteActor: Excepción al resolver actor remoto: " . $e->getMessage() . " en " . $e->getFile() . ":" . $e->getLine());
            return $account ?: null;
        }
    }

    /**
     * Verifica la firma HTTP Signature de la petición entrante.
     */
    private static function retryVerifyWithFreshKey(string $body, ?array $activity = null): bool {
        $headers = \KutSocial\Router::getAllHeaders();
        $sigHeader = $headers['Signature'] ?? $headers['signature'] ?? '';
        if (empty($sigHeader)) {
            $authHeader = $headers['Authorization'] ?? $headers['authorization'] ?? $_SERVER['HTTP_AUTHORIZATION'] ?? '';
            if (stripos($authHeader, 'Signature ') === 0) {
                $sigHeader = substr($authHeader, 10);
            }
        }
        if (!preg_match('/keyId="([^"]+)"/', $sigHeader, $m)) {
            return false;
        }
        $actorUrl = explode('#', $m[1])[0];
        if (!\KutSocial\SecurityHelper::isSafeExternalUrl($actorUrl)) {
            return false;
        }
        try {
            $acc = self::getOrRegisterRemoteActor($actorUrl, true);
        } catch (\Throwable $e) {
            return false;
        }
        if (!$acc) {
            return false;
        }
        self::log("postInbox: Reintentando verificación de firma con clave refrescada para $actorUrl");
        return self::verifyHttpSignature($body, $activity);
    }

    private static function verifyHttpSignature(string $body, ?array $activity = null): bool {
        $headers = \KutSocial\Router::getAllHeaders();
        $sigHeader = $headers['Signature'] ?? $headers['signature'] ?? '';

        if (empty($sigHeader)) {
            $authHeader = $headers['Authorization'] ?? $headers['authorization'] ?? $_SERVER['HTTP_AUTHORIZATION'] ?? '';
            if (stripos($authHeader, 'Signature ') === 0) {
                $sigHeader = substr($authHeader, 10);
            }
        }

        if (empty($sigHeader)) {
            self::log("verifyHttpSignature: Falta el encabezado Signature");
            return false;
        }

        self::debugLog("verifyHttpSignature: Analizando encabezado Signature");

        // Parsear cabecera Signature: keyId="...",algorithm="...",headers="...",signature="..."
        $parts = [];
        preg_match_all('/([a-zA-Z0-9_-]+)="([^"]+)"/', $sigHeader, $matches);
        if (empty($matches[1])) {
            preg_match_all('/([a-zA-Z0-9_-]+)=["\']?([^",\s]+)["\']?/', $sigHeader, $matches);
        }
        if (!empty($matches[1])) {
            foreach ($matches[1] as $idx => $key) {
                $parts[$key] = $matches[2][$idx];
            }
        }

        if (empty($parts['keyId']) || empty($parts['signature'])) {
            self::log("verifyHttpSignature: Campos obligatorios keyId o signature ausentes");
            return false;
        }

        if (empty($parts['headers'])) {
            $parts['headers'] = 'date';
        }

        $headersLower = array_change_key_case($headers, CASE_LOWER);
        $headerNames = array_values(array_filter(array_map(fn($h) => strtolower(trim($h)), explode(' ', $parts['headers']))));

        // Exigir cabeceras mínimas de seguridad en la firma
        $method = strtoupper($_SERVER['REQUEST_METHOD'] ?? 'POST');
        $requiredHeaders = ['(request-target)', 'date'];
        if ($method === 'POST' && $body !== '') {
            $requiredHeaders[] = 'digest';
        }
        foreach ($requiredHeaders as $reqH) {
            if (!in_array($reqH, $headerNames, true)) {
                self::log("verifyHttpSignature: Falta cabecera obligatoria '$reqH' en Signature headers");
                return false;
            }
        }

        // Validar ventana de tiempo en Date (±12 horas, estándar Mastodon para reintentos)
        $dateVal = $headersLower['date'] ?? $_SERVER['HTTP_DATE'] ?? '';
        $dateTs = $dateVal !== '' ? strtotime($dateVal) : false;
        if ($dateTs === false || abs(time() - $dateTs) > 43200) {
            self::log("verifyHttpSignature: Cabecera Date ausente, inválida o fuera de ventana (±12h): '$dateVal'");
            return false;
        }

        // Validar Digest SHA-256 para peticiones POST con cuerpo (prefijo sha-256/SHA-256 insensible a mayúsculas según RFC 3230)
        if ($method === 'POST' && $body !== '') {
            $digestVal = trim((string)($headersLower['digest'] ?? $_SERVER['HTTP_DIGEST'] ?? ''));
            $expectedB64 = base64_encode(hash('sha256', $body, true));
            $digestOk = false;
            foreach (explode(',', $digestVal) as $dPart) {
                if (preg_match('/^sha-256\s*=\s*([A-Za-z0-9+\/=]+)$/i', trim($dPart), $dm)) {
                    if (hash_equals($expectedB64, $dm[1])) {
                        $digestOk = true;
                        break;
                    }
                }
            }
            if (!$digestOk) {
                self::log("verifyHttpSignature: Digest SHA-256 inválido o ausente");
                return false;
            }
        }

        // Validar que el host de keyId coincida con el actor, sea subdominio hermano o pertenezca a un relay aceptado
        if ($activity === null && $body !== '') {
            $decoded = json_decode($body, true);
            if (is_array($decoded)) {
                $activity = $decoded;
            }
        }
        if (is_array($activity) && !empty($activity['actor'])) {
            $actorUrl = is_array($activity['actor']) ? ($activity['actor']['id'] ?? '') : (string)$activity['actor'];
            $keyIdHost = strtolower((string)(parse_url($parts['keyId'], PHP_URL_HOST) ?? ''));
            $actorHost = strtolower((string)(parse_url($actorUrl, PHP_URL_HOST) ?? ''));
            $hostMatches = ($keyIdHost !== '' && $actorHost !== '' && (
                $keyIdHost === $actorHost ||
                str_ends_with($keyIdHost, '.' . $actorHost) ||
                str_ends_with($actorHost, '.' . $keyIdHost)
            ));
            if (!$hostMatches && $keyIdHost !== '') {
                try {
                    $dbRelay = Database::connect();
                    $stmtRel = $dbRelay->prepare("SELECT inbox_url FROM relays WHERE status = 'accepted'");
                    $stmtRel->execute();
                    foreach ($stmtRel->fetchAll(\PDO::FETCH_COLUMN) as $rInbox) {
                        $rHost = strtolower((string)(parse_url((string)$rInbox, PHP_URL_HOST) ?? ''));
                        if ($rHost !== '' && $rHost === $keyIdHost) {
                            $hostMatches = true;
                            break;
                        }
                    }
                } catch (\Throwable $e) {}
            }
            if (!$hostMatches) {
                self::log("verifyHttpSignature: Host de keyId ('$keyIdHost') no coincide con host del actor ('$actorHost')");
                return false;
            }
        }

        self::log("verifyHttpSignature: keyId '{$parts['keyId']}'");

        // Obtener la llave pública del actor remoto y verificar su owner
        $keyOwner = null;
        $publicKey = self::fetchRemotePublicKey($parts['keyId'], $keyOwner);
        if (!$publicKey) {
            self::log("verifyHttpSignature: No se pudo obtener la clave pública remota para keyId '{$parts['keyId']}'");
            return false;
        }
        if (is_array($activity) && !empty($activity['actor']) && $keyOwner) {
            $actActor = is_array($activity['actor']) ? ($activity['actor']['id'] ?? '') : (string)$activity['actor'];
            $actType = (string)($activity['type'] ?? '');
            if ($actActor !== '' && strcasecmp(rtrim($keyOwner, '/'), rtrim($actActor, '/')) !== 0 && $actType !== 'Announce') {
                self::log("verifyHttpSignature: Owner de clave ('$keyOwner') no coincide con actor ('$actActor')");
                return false;
            }
        }

        // Construir string firmado
        $signedLines = [];
        
        foreach ($headerNames as $headerNameLower) {
            if ($headerNameLower === '(request-target)') {
                $reqMethod = strtolower($_SERVER['REQUEST_METHOD'] ?? 'POST');
                $uri = parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH);
                $query = parse_url($_SERVER['REQUEST_URI'], PHP_URL_QUERY);
                if ($query) {
                    $uri .= '?' . $query;
                }
                $signedLines[] = "(request-target): $reqMethod $uri";
            } elseif ($headerNameLower === 'host') {
                $hostVal = $headersLower['host'] ?? $_SERVER['HTTP_HOST'] ?? $_SERVER['SERVER_NAME'] ?? '';
                $signedLines[] = "host: $hostVal";
            } elseif ($headerNameLower === 'date') {
                $signedLines[] = "date: $dateVal";
            } elseif ($headerNameLower === 'digest') {
                $digestVal = $headersLower['digest'] ?? $_SERVER['HTTP_DIGEST'] ?? '';
                $signedLines[] = "digest: $digestVal";
            } elseif ($headerNameLower === 'content-type') {
                $ctVal = $headersLower['content-type'] ?? $_SERVER['CONTENT_TYPE'] ?? $_SERVER['HTTP_CONTENT_TYPE'] ?? '';
                $signedLines[] = "content-type: $ctVal";
            } else {
                $key = 'HTTP_' . strtoupper(str_replace('-', '_', $headerNameLower));
                $val = $headersLower[$headerNameLower] ?? $_SERVER[$key] ?? '';
                $signedLines[] = "$headerNameLower: $val";
            }
        }

        $signingString = implode("\n", $signedLines);
        $signatureVal = base64_decode($parts['signature']);

        self::debugLog("verifyHttpSignature: Cadena firmada construida:\n" . $signingString);

        $keyRes = @openssl_pkey_get_public($publicKey);
        if (!$keyRes) {
            self::log("verifyHttpSignature: Clave pública inválida para OpenSSL");
            return false;
        }

        $algo = OPENSSL_ALGO_SHA256;
        $sigAlgo = strtolower($parts['algorithm'] ?? 'rsa-sha256');
        if (str_contains($sigAlgo, 'sha512')) {
            $algo = OPENSSL_ALGO_SHA512;
        }

        $ok = openssl_verify($signingString, $signatureVal, $keyRes, $algo);
        self::log("verifyHttpSignature: openssl_verify() retorno: " . $ok);
        return $ok === 1;
    }

    private static function fetchRemotePublicKey(string $keyId, ?string &$keyOwner = null): ?string {
        self::log("fetchRemotePublicKey: Consultando keyId: $keyId");
        try {
            // Si el keyId es local o ya está registrado, evitar petición de red/loopback
            $parsedUrl = parse_url($keyId);
            $host = $parsedUrl['host'] ?? '';
            $currentHost = $_SERVER['HTTP_HOST'] ?? 'localhost';
            $path = $parsedUrl['path'] ?? '';
            
            $db = Database::connect();
            
            // 1. Caso actor local
            if (strtolower($host) === strtolower($currentHost)) {
                if (preg_match('@^/users/([^/]+)@', $path, $matches)) {
                    $username = strtolower($matches[1]);
                    $stmt = $db->prepare("SELECT public_key FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
                    $stmt->execute([$username]);
                    $publicKey = $stmt->fetchColumn();
                    if ($publicKey) {
                        self::log("fetchRemotePublicKey: Clave pública local recuperada de la BD para '$username'");
                        return $publicKey;
                    }
                }
            }
            
            // 2. Caso actor remoto ya registrado en base de datos
            $pathParts = array_filter(explode('/', $path));
            $usernameCandidate = end($pathParts);
            if ($usernameCandidate) {
                if (str_contains($usernameCandidate, '#')) {
                    $usernameCandidate = explode('#', $usernameCandidate)[0];
                }
                $actorUrlCandidate = $keyId;
                if (str_contains($actorUrlCandidate, '#')) {
                    $actorUrlCandidate = explode('#', $actorUrlCandidate)[0];
                }
                $stmt = $db->prepare("
                    SELECT public_key FROM accounts 
                    WHERE (username = ? AND domain = ?) 
                       OR url = ? 
                       OR inbox_url = ? 
                       OR inbox_url = ?
                    LIMIT 1
                ");
                $stmt->execute([
                    strtolower($usernameCandidate), 
                    strtolower($host), 
                    $actorUrlCandidate, 
                    $actorUrlCandidate . '/inbox', 
                    $actorUrlCandidate
                ]);
                $publicKey = $stmt->fetchColumn();
                if ($publicKey) {
                    self::log("fetchRemotePublicKey: Clave pública remota recuperada de la BD para '{$usernameCandidate}@{$host}'");
                    return $publicKey;
                }
            }

            if (!\KutSocial\SecurityHelper::isSafeExternalUrl($keyId)) {
                self::log("fetchRemotePublicKey: URL bloqueada por política SSRF: $keyId");
                return null;
            }

            $ch = curl_init($keyId);
            $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            curl_setopt_array($ch, [
                CURLOPT_RETURNTRANSFER => true,
                CURLOPT_FOLLOWLOCATION => false,
                CURLOPT_HTTPHEADER => [
                    "Accept: application/activity+json, application/ld+json",
                    "User-Agent: KutSocial/1.0; (+https://$domain)"
                ],
                CURLOPT_CONNECTTIMEOUT => 3,
                CURLOPT_TIMEOUT => 8,
                CURLOPT_SSL_VERIFYPEER => \KutSocial\Database::verifySsl(),
                CURLOPT_SSL_VERIFYHOST => \KutSocial\Database::verifySsl() ? 2 : 0
            ]);
            $resp = curl_exec($ch);
            $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
            curl_close($ch);

            self::log("fetchRemotePublicKey: HTTP status: $httpCode");

            if (!$resp) {
                self::log("fetchRemotePublicKey: Respuesta vacía al consultar keyId");
                return null;
            }

            $json = json_decode($resp, true);
            if (is_array($json)) {
                if (isset($json['publicKey']['publicKeyPem']) && is_string($json['publicKey']['publicKeyPem'])) {
                    $keyOwner = (string)($json['publicKey']['owner'] ?? $json['id'] ?? '');
                    self::log("fetchRemotePublicKey: Clave pública encontrada en publicKey.publicKeyPem");
                    return $json['publicKey']['publicKeyPem'];
                }
                if (isset($json['publicKeyPem']) && is_string($json['publicKeyPem'])) {
                    $keyOwner = (string)($json['owner'] ?? $json['id'] ?? '');
                    self::log("fetchRemotePublicKey: Clave pública encontrada en publicKeyPem de la raíz");
                    return $json['publicKeyPem'];
                }
            }
            self::log("fetchRemotePublicKey: No se encontró publicKeyPem en la respuesta: " . substr($resp, 0, 200));
        } catch (\Throwable $e) {
            self::log("fetchRemotePublicKey: Excepción: " . $e->getMessage() . " en " . $e->getFile() . ":" . $e->getLine());
        }
        return null;
    }

    public static function resolveWebfinger(string $acct): ?array {
        $acct = ltrim($acct, '@');
        $parts = explode('@', $acct);
        if (count($parts) !== 2) {
            return null;
        }
        $username = strtolower($parts[0]);
        $domain = strtolower($parts[1]);

        $serverHost = strtolower(explode(':', $_SERVER['HTTP_HOST'] ?? 'localhost')[0]);
        if ($domain === $serverHost || $domain === 'localhost') {
            $db = Database::connect();
            $stmt = $db->prepare("SELECT * FROM accounts WHERE LOWER(username) = LOWER(?) AND (domain IS NULL OR domain = '') AND password_hash IS NOT NULL AND password_hash != '' LIMIT 1");
            $stmt->execute([$username]);
            $localAcc = $stmt->fetch();
            if ($localAcc) {
                return $localAcc;
            }
        }

        $url = "https://$domain/.well-known/webfinger?resource=acct:$username@$domain";
        if (!\KutSocial\SecurityHelper::isSafeExternalUrl($url)) {
            return null;
        }
        self::log("resolveWebfinger: Resolviendo $acct vía $url");

        try {
            $ch = curl_init($url);
            $localDomain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            curl_setopt_array($ch, [
                CURLOPT_RETURNTRANSFER => true,
                CURLOPT_HTTPHEADER => [
                    "Accept: application/jrd+json, application/json",
                    "User-Agent: KutSocial/1.0; (+https://$localDomain)"
                ],
                CURLOPT_CONNECTTIMEOUT => 3,
                CURLOPT_TIMEOUT => 15,
                CURLOPT_SSL_VERIFYPEER => \KutSocial\Database::verifySsl(),
                CURLOPT_SSL_VERIFYHOST => \KutSocial\Database::verifySsl() ? 2 : 0
            ]);
            $resp = curl_exec($ch);
            $curlErr = curl_error($ch);
            $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
            curl_close($ch);

            if ($resp === false) {
                self::log("resolveWebfinger: Curl failed for $url. Error: $curlErr (HTTP Status: $httpCode)");
                return null;
            }

            $json = json_decode($resp, true);
            if (!isset($json['links'])) {
                self::log("resolveWebfinger: Respuesta webfinger inválida (sin links)");
                return null;
            }

            foreach ($json['links'] as $link) {
                if (isset($link['rel']) && $link['rel'] === 'self' && isset($link['href'])) {
                    return self::getOrRegisterRemoteActor($link['href']);
                }
            }
        } catch (\Exception $e) {
            self::log("resolveWebfinger: Excepción: " . $e->getMessage());
        }
        return null;
    }

    public static function broadcastProfileUpdate(array $account): void {
        $db = Database::connect();
        
        // 1. Obtener lista de seguidores remotos (follows con status = 'accepted')
        $stmt = $db->prepare("
            SELECT a.inbox_url 
            FROM follows f
            JOIN accounts a ON f.account_id = a.id
            WHERE f.target_account_id = ? AND f.status = 'accepted' AND a.domain IS NOT NULL
        ");
        $stmt->execute([$account['id']]);
        $followers = $stmt->fetchAll(PDO::FETCH_COLUMN);

        if (empty($followers)) {
            self::log("broadcastProfileUpdate: El usuario no tiene seguidores remotos a los cuales notificar");
            return;
        }

        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $localActorUrl = "$proto://$domain/users/{$account['username']}";
        $actorArray = self::makeActorArray($account);

        $updateActivity = [
            '@context' => [
                'https://www.w3.org/ns/activitystreams',
                'https://w3id.org/security/v1'
            ],
            'id' => $localActorUrl . '#updates/profile-' . bin2hex(random_bytes(8)),
            'type' => 'Update',
            'actor' => $localActorUrl,
            'object' => $actorArray
        ];

        self::log("broadcastProfileUpdate: Enviando Update a " . count($followers) . " seguidores remotos");

        foreach ($followers as $inboxUrl) {
            if (!empty($inboxUrl)) {
                \KutSocial\Queue::enqueue('Update', $updateActivity, $inboxUrl);
            }
        }

        \KutSocial\Queue::triggerAsync($domain);
    }

    private static function getCollectionCount($property): int {
        if (empty($property)) return 0;
        if (is_array($property)) {
            if (isset($property['totalItems'])) {
                return (int)$property['totalItems'];
            }
            if (isset($property['id']) && is_string($property['id'])) {
                return self::fetchCollectionTotalItems($property['id']);
            }
        } elseif (is_string($property)) {
            return self::fetchCollectionTotalItems($property);
        }
        return 0;
    }

    private static function fetchCollectionTotalItems(string $url): int {
        if (empty($url)) return 0;
        try {
            $ch = curl_init($url);
            $localDomain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            curl_setopt_array($ch, [
                CURLOPT_RETURNTRANSFER => true,
                CURLOPT_HTTPHEADER => [
                    "Accept: application/activity+json, application/ld+json",
                    "User-Agent: KutSocial/1.0; (+https://$localDomain)"
                ],
                CURLOPT_CONNECTTIMEOUT => 3,
                CURLOPT_TIMEOUT => 4,
                CURLOPT_SSL_VERIFYPEER => \KutSocial\Database::verifySsl(),
                CURLOPT_SSL_VERIFYHOST => \KutSocial\Database::verifySsl() ? 2 : 0
            ]);
            $resp = curl_exec($ch);
            curl_close($ch);
            if ($resp) {
                $json = json_decode($resp, true);
                if (isset($json['totalItems'])) {
                    return (int)$json['totalItems'];
                }
            }
        } catch (\Exception $e) {
            // Ignorar
        }
        return 0;
    }

    private static function handleLike(array $localAccount, array $activity): void {
        $actorUrl = $activity['actor'] ?? '';
        $objectUrl = $activity['object'] ?? '';
        if (empty($actorUrl) || empty($objectUrl)) return;

        $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
        if (!$remoteAccount) return;

        $db = Database::connect();
        $stmt = $db->prepare("SELECT id FROM statuses WHERE uri = ? LIMIT 1");
        $stmt->execute([$objectUrl]);
        $statusId = $stmt->fetchColumn();

        if ($statusId) {
            $stmtFav = $db->prepare(Database::insertIgnoreSql('favourites', 'account_id, status_id', '?, ?'));
            $stmtFav->execute([$remoteAccount['id'], $statusId]);
            self::log("handleLike: Registrada interacción Like de actor {$remoteAccount['username']} en post {$statusId}");

            \KutSocial\NotificationHelper::notifyFavourite((int)$statusId, (int)$remoteAccount['id']);
        }
    }

    private static function handleUpdate(array $localAccount, array $activity): void {
        $object = $activity['object'] ?? null;
        if (!is_array($object)) {
            return;
        }
        $type = $object['type'] ?? '';
        $supported = ['Note', 'Question', 'Audio', 'Article', 'Page', 'Video', 'Document', 'Event'];
        if (!in_array($type, $supported, true)) {
            return;
        }
        $uri = (string)($object['id'] ?? '');
        if ($uri === '') {
            return;
        }

        $db = Database::connect();
        Database::ensureStatusEditsSchema($db);
        $stmt = $db->prepare("SELECT id, content, sensitive, spoiler_text, media_attachments, created_at, edited_at FROM statuses WHERE uri = ? LIMIT 1");
        $stmt->execute([$uri]);
        $existing = $stmt->fetch();
        if (!$existing) {
            return;
        }

        $newContent = \KutSocial\SecurityHelper::sanitizeRemoteHtml(self::extractObjectContent($object));
        $newSensitive = !empty($object['sensitive']) ? 1 : 0;
        $newSpoiler = trim((string)($object['summary'] ?? ''));

        // Guardar versión previa en status_edits si cambió el contenido o advertencia
        $prevContent = (string)($existing['content'] ?? '');
        if ($newContent !== $prevContent || $newSpoiler !== (string)($existing['spoiler_text'] ?? '') || $newSensitive !== (int)($existing['sensitive'] ?? 0)) {
            $prevTime = !empty($existing['edited_at']) ? $existing['edited_at'] : $existing['created_at'];
            $stmtEdit = $db->prepare("INSERT INTO status_edits (status_id, content, spoiler_text, sensitive, media_attachments, created_at) VALUES (?, ?, ?, ?, ?, ?)");
            $stmtEdit->execute([
                (int)$existing['id'],
                $prevContent,
                (string)($existing['spoiler_text'] ?? ''),
                (int)($existing['sensitive'] ?? 0),
                $existing['media_attachments'] ?? null,
                $prevTime
            ]);
        }

        $editedAt = !empty($object['updated']) ? gmdate('Y-m-d H:i:s', strtotime((string)$object['updated']) ?: time()) : Database::nowUtc();
        $stmtUpd = $db->prepare("UPDATE statuses SET content = ?, sensitive = ?, spoiler_text = ?, edited_at = ? WHERE id = ?");
        $stmtUpd->execute([$newContent, $newSensitive, $newSpoiler, $editedAt, (int)$existing['id']]);
        self::log("handleUpdate: Status {$existing['id']} actualizado ($uri)");
    }

    private static function handleAnnounce(array $localAccount, array $activity): void {
        $actorUrl = $activity['actor'] ?? '';
        $rawObject = $activity['object'] ?? '';
        if (empty($actorUrl) || empty($rawObject)) return;

        $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
        if (!$remoteAccount) return;

        $db = Database::connect();
        $origStatusId = null;
        if (is_array($rawObject)) {
            $objectUrl = (string)($rawObject['id'] ?? ($rawObject['url'] ?? ''));
            if (!empty($rawObject['type']) && !empty($rawObject['attributedTo'])) {
                $attr = is_array($rawObject['attributedTo']) ? ($rawObject['attributedTo'][0] ?? '') : $rawObject['attributedTo'];
                if ($attr) {
                    $origStatusId = self::saveRemoteStatus($rawObject, (string)$attr);
                }
            }
            if (!$origStatusId && $objectUrl !== '') {
                $origStatusId = self::fetchAndRegisterRemoteStatus($objectUrl);
            }
        } else {
            $objectUrl = (string)$rawObject;
            $origStatusId = self::fetchAndRegisterRemoteStatus($objectUrl);
        }
        if (!$origStatusId) return;

        $uri = $activity['id'] ?? ($objectUrl . '/reblog/' . bin2hex(random_bytes(4)));
        $createdAt = $activity['published'] ?? date('c');

        $stmtCheck = $db->prepare("SELECT id FROM statuses WHERE account_id = ? AND reblog_of_id = ? AND content = '' LIMIT 1");
        $stmtCheck->execute([$remoteAccount['id'], $origStatusId]);
        if ($stmtCheck->fetchColumn()) {
            self::log("handleAnnounce: Reblog ya registrado. Ignorando.");
            return;
        }

        $stmtIns = $db->prepare("
            INSERT INTO statuses (account_id, uri, content, visibility, reblog_of_id, created_at)
            VALUES (?, ?, '', 'public', ?, ?)
        ");
        $stmtIns->execute([$remoteAccount['id'], $uri, $origStatusId, Database::nowUtc()]);
        self::log("handleAnnounce: Registrada actividad de Announce de actor {$remoteAccount['username']} para post {$origStatusId}");

        \KutSocial\NotificationHelper::notifyReblog((int)$origStatusId, (int)$remoteAccount['id']);
    }

    private static function extractObjectContent(array $object): string {
        $raw = (string)($object['content'] ?? '');
        if (trim(strip_tags($raw)) === '' && !empty($object['contentMap']) && is_array($object['contentMap'])) {
            $raw = (string)($object['contentMap']['es'] ?? $object['contentMap']['en'] ?? reset($object['contentMap']) ?: '');
        }
        if (trim(strip_tags($raw)) === '' && !empty($object['summary']) && is_string($object['summary'])) {
            $raw = $object['summary'];
        }
        $content = \KutSocial\SecurityHelper::sanitizeRemoteHtml($raw);
        if (!empty($object['name']) && is_string($object['name']) && !str_contains($content, $object['name'])) {
            $content = '<strong>' . htmlspecialchars($object['name'], ENT_QUOTES, 'UTF-8') . '</strong><br>' . $content;
        }
        return \KutSocial\SecurityHelper::sanitizeRemoteHtml($content);
    }

    private static function extractQuoteUrl(array $object): ?string {
        foreach (['quote', 'quoteUrl', 'quoteUri', '_misskey_quote'] as $key) {
            if (empty($object[$key])) continue;
            $val = $object[$key];
            if (is_string($val) && filter_var($val, FILTER_VALIDATE_URL)) {
                return $val;
            }
            if (is_array($val)) {
                $nested = $val['id'] ?? $val['url'] ?? null;
                if (is_string($nested) && filter_var($nested, FILTER_VALIDATE_URL)) {
                    return $nested;
                }
            }
        }
        return null;
    }

    /**
     * Intenta resolver y rellenar en DB un estado remoto que quedó vacío o sin reblog_of_id.
     */
    public static function hydrateEmptyStatus(int $statusId, string $uri): ?array {
        if ($statusId <= 0 || empty($uri)) return null;
        try {
            $resp = self::executeSignedGet($uri);
            if (!$resp) return null;
            $json = json_decode($resp, true);
            if (!is_array($json)) return null;

            $db = Database::connect();
            $type = $json['type'] ?? '';

            if ($type === 'Announce' && !empty($json['object'])) {
                $obj = $json['object'];
                $origId = null;
                if (is_string($obj) && filter_var($obj, FILTER_VALIDATE_URL)) {
                    $origId = self::fetchAndRegisterRemoteStatus($obj);
                } elseif (is_array($obj)) {
                    $attr = $obj['attributedTo'] ?? '';
                    if (is_array($attr)) $attr = $attr[0] ?? '';
                    if ($attr) {
                        $origId = self::saveRemoteStatus($obj, (string)$attr);
                    }
                    if (!$origId && !empty($obj['id']) && is_string($obj['id'])) {
                        $origId = self::fetchAndRegisterRemoteStatus($obj['id']);
                    }
                }
                if ($origId && $origId !== $statusId) {
                    $db->prepare("UPDATE statuses SET reblog_of_id = ? WHERE id = ?")->execute([$origId, $statusId]);
                    return ['reblog_of_id' => $origId];
                }
                return null;
            }

            $object = ($type === 'Create' && is_array($json['object'] ?? null)) ? $json['object'] : $json;
            $objType = $object['type'] ?? '';
            $supported = ['Note', 'Question', 'Audio', 'Article', 'Page', 'Video', 'Document', 'Event'];
            if (!in_array($objType, $supported, true)) return null;

            $content = self::extractObjectContent($object);
            $quoteUrl = self::extractQuoteUrl($object);
            $reblogOfId = $quoteUrl ? self::fetchAndRegisterRemoteStatus($quoteUrl) : null;
            if ($reblogOfId === $statusId) $reblogOfId = null;

            if ($content !== '' || $reblogOfId !== null) {
                $db->prepare("UPDATE statuses SET content = CASE WHEN content = '' THEN ? ELSE content END, reblog_of_id = COALESCE(reblog_of_id, ?) WHERE id = ?")
                   ->execute([$content, $reblogOfId, $statusId]);
                return ['content' => $content, 'reblog_of_id' => $reblogOfId];
            }
        } catch (\Throwable $e) {
            self::log("hydrateEmptyStatus($statusId) Error: " . $e->getMessage());
        }
        return null;
    }

    public static function fetchAndRegisterRemoteStatus(string $url, bool $forceRefresh = false, int $depth = 0): ?int {
        if ($depth > 2) {
            return null;
        }
        $db = Database::connect();
        $stmtCheck = $db->prepare("SELECT id FROM statuses WHERE uri = ? LIMIT 1");
        $stmtCheck->execute([$url]);
        $existingId = $stmtCheck->fetchColumn();
        if ($existingId && !$forceRefresh) {
            return (int)$existingId;
        }

        try {
            $resp = self::executeSignedGet($url);
            if (!$resp) {
                return $existingId ? (int)$existingId : null;
            }

            $json = json_decode($resp, true);
            if (!$json) return $existingId ? (int)$existingId : null;

            if (isset($json['type']) && ($json['type'] === 'Create' || $json['type'] === 'Announce') && isset($json['object'])) {
                $object = $json['object'];
                if ($json['type'] === 'Announce' && is_string($object) && filter_var($object, FILTER_VALIDATE_URL)) {
                    return self::fetchAndRegisterRemoteStatus($object, $forceRefresh, $depth + 1);
                }
                $actorUrl = $json['actor'] ?? ($object['attributedTo'] ?? '');
                if (is_array($object) && empty($object['published']) && !empty($json['published'])) {
                    $object['published'] = $json['published'];
                }
            } else {
                $object = $json;
                $actorUrl = $json['attributedTo'] ?? '';
            }

            $supportedStatusTypes = ['Note', 'Question', 'Audio', 'Article', 'Page', 'Video', 'Document', 'Event'];
            if (is_array($object) && isset($object['type']) && in_array($object['type'], $supportedStatusTypes)) {
                if (empty($actorUrl) && is_array($object) && isset($object['attributedTo'])) {
                    $actorUrl = $object['attributedTo'];
                }
                if (is_array($actorUrl)) {
                    $actorUrl = $actorUrl[0] ?? '';
                }
                if (empty($actorUrl)) {
                    return $existingId ? (int)$existingId : null;
                }
                return self::saveRemoteStatus($object, $actorUrl);
            }
        } catch (\Throwable $e) {
            self::log("fetchAndRegisterRemoteStatus Error: " . $e->getMessage());
        }
        return $existingId ? (int)$existingId : null;
    }

    public static function saveRemoteStatus(array $object, string $actorUrl): ?int {
        $type = $object['type'] ?? '';
        $supportedStatusTypes = ['Note', 'Question', 'Audio', 'Article', 'Page', 'Video', 'Document', 'Event'];
        if (!in_array($type, $supportedStatusTypes)) {
            return null;
        }

        $remoteAccount = self::getOrRegisterRemoteActor($actorUrl);
        if (!$remoteAccount) {
            return null;
        }

        $db = Database::connect();
        $uri = $object['id'] ?? '';
        if (empty($uri)) {
            return null;
        }

        $rawDate = $object['published'] ?? $object['publishedAt'] ?? $object['datePublished'] ?? $object['pubDate'] ?? $object['startTime'] ?? null;
        if (empty($rawDate) && !empty($object['attachment'])) {
            $attList = (is_array($object['attachment']) && !isset($object['attachment'][0])) ? [$object['attachment']] : $object['attachment'];
            if (is_array($attList)) {
                foreach ($attList as $att) {
                    if (is_array($att) && (!empty($att['published']) || !empty($att['datePublished']) || !empty($att['pubDate']))) {
                        $rawDate = $att['published'] ?? $att['datePublished'] ?? $att['pubDate'];
                        break;
                    }
                }
            }
        }

        $stmtCheck = $db->prepare("SELECT id FROM statuses WHERE uri = ? LIMIT 1");
        $stmtCheck->execute([$uri]);
        $existingId = $stmtCheck->fetchColumn();
        if ($existingId) {
            if (!empty($rawDate) && ($ts = strtotime($rawDate)) !== false) {
                $stmtUpdateDate = $db->prepare("UPDATE statuses SET created_at = ? WHERE id = ?");
                $stmtUpdateDate->execute([gmdate('Y-m-d H:i:s', $ts), (int)$existingId]);
            }
            return (int)$existingId;
        }

        $content = \KutSocial\SecurityHelper::sanitizeRemoteHtml((string)($object['content'] ?? ''));
        $createdAt = $rawDate ?? date('c');
        $visibility = self::determineVisibility($object);

        $attachments = [];
        if (!empty($object['attachment'])) {
            $attachmentList = (is_array($object['attachment']) && !isset($object['attachment'][0])) ? [$object['attachment']] : $object['attachment'];
            if (is_array($attachmentList)) {
                foreach ($attachmentList as $att) {
                    $attType = $att['type'] ?? '';
                    if ($attType === 'Document' || $attType === 'Image' || $attType === 'Video' || $attType === 'Audio') {
                        $url = '';
                        if (isset($att['url'])) {
                            if (is_string($att['url'])) {
                                $url = $att['url'];
                            } elseif (is_array($att['url'])) {
                                if (isset($att['url']['href'])) {
                                    $url = $att['url']['href'];
                                } else {
                                    foreach ($att['url'] as $subUrl) {
                                        if (is_array($subUrl) && isset($subUrl['href'])) {
                                            $url = $subUrl['href'];
                                            break;
                                        } elseif (is_string($subUrl)) {
                                            $url = $subUrl;
                                            break;
                                        }
                                    }
                                }
                            }
                        } elseif (isset($att['href']) && is_string($att['href'])) {
                            $url = $att['href'];
                        }

                        if (empty($url)) {
                            continue;
                        }

                        $mimeType = $att['mediaType'] ?? $att['mimeType'] ?? '';
                        if (!empty($mimeType)) {
                            $mediaApiType = \KutSocial\Controllers\MastodonApiController::detectMediaType($mimeType);
                        } else {
                            $mediaApiType = \KutSocial\Controllers\MastodonApiController::detectMediaTypeFromUrl($url);
                        }
                        if ($attType === 'Audio') {
                            $mediaApiType = 'audio';
                        }
                        if ($mediaApiType === 'unknown') {
                            continue;
                        }

                        $previewUrl = $url;
                        if ($mediaApiType === 'video' || $mediaApiType === 'audio') {
                            $previewUrl = $att['icon']['url'] ?? $att['preview_url'] ?? $url;
                        }

                        $description = $att['name'] ?? $att['summary'] ?? $att['description'] ?? '';
                        $attachments[] = [
                            'id' => bin2hex(random_bytes(6)),
                            'type' => $mediaApiType,
                            'url' => $url,
                            'preview_url' => $previewUrl,
                            'remote_url' => $url,
                            'description' => $description
                        ];
                    }
                }
            }
        }
        if ($type === 'Audio' && empty($attachments) && !empty($object['url'])) {
            $audioUrl = is_string($object['url']) ? $object['url'] : ($object['url']['href'] ?? '');
            if (!empty($audioUrl)) {
                $attachments[] = [
                    'id' => bin2hex(random_bytes(6)),
                    'type' => 'audio',
                    'url' => $audioUrl,
                    'preview_url' => $audioUrl,
                    'remote_url' => $audioUrl,
                    'description' => $object['name'] ?? ''
                ];
            }
        }

        if (!empty($object['name']) && is_string($object['name']) && !str_contains($content, $object['name'])) {
            $content = '<strong>' . htmlspecialchars($object['name'], ENT_QUOTES, 'UTF-8') . '</strong><br>' . $content;
        }

        $mediaJson = !empty($attachments) ? json_encode($attachments, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) : null;

        $inReplyToUri = $object['inReplyTo'] ?? null;
        if (is_array($inReplyToUri)) {
            $inReplyToUri = $inReplyToUri['id'] ?? $inReplyToUri[0] ?? null;
        }
        if (!is_string($inReplyToUri) || empty($inReplyToUri)) {
            $inReplyToUri = null;
        }

        $inReplyToId = null;
        $inReplyToAccountId = null;
        if ($inReplyToUri) {
            $stmtReply = $db->prepare("SELECT id, account_id FROM statuses WHERE uri = ? LIMIT 1");
            $stmtReply->execute([$inReplyToUri]);
            $parentRow = $stmtReply->fetch();
            if ($parentRow) {
                $inReplyToId = $parentRow['id'];
                $inReplyToAccountId = $parentRow['account_id'];
            }
        }

        $quoteUrl = $object['quoteUrl'] ?? $object['quoteUri'] ?? null;
        $reblogOfId = null;
        if ($quoteUrl) {
            $reblogOfId = self::fetchAndRegisterRemoteStatus($quoteUrl);
        }

        $editedAt = null;
        if (!empty($object['updated']) && ($updTs = strtotime((string)$object['updated'])) !== false) {
            $crtTs = strtotime((string)$createdAt) ?: 0;
            if ($updTs > $crtTs) {
                $editedAt = gmdate('Y-m-d H:i:s', $updTs);
            }
        }

        Database::ensureStatusEditsSchema($db);
        $stmtIns = $db->prepare("
            INSERT INTO statuses (account_id, uri, content, visibility, created_at, edited_at, media_attachments, in_reply_to_id, in_reply_to_url, in_reply_to_account_id, reblog_of_id)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ");
        $stmtIns->execute([
            $remoteAccount['id'],
            $uri,
            $content,
            $visibility,
            gmdate('Y-m-d H:i:s', strtotime($createdAt)),
            $editedAt,
            $mediaJson,
            $inReplyToId,
            $inReplyToUri,
            $inReplyToAccountId,
            $reblogOfId
        ]);

        $newStatusId = Database::lastInsertId($db, 'statuses');
        \KutSocial\NotificationHelper::fetchAndSaveLinkCard($newStatusId, $content);
        \KutSocial\NotificationHelper::indexStatusEntities($db, $newStatusId, $content, (int)$remoteAccount['id'], $inReplyToAccountId ? (int)$inReplyToAccountId : null);

        return $newStatusId;
    }

    /**
     * Endpoint de Seguidores: /users/{username}/followers
     */
    public static function getFollowers(array $params): void {
        $username = $params['username'] ?? '';
        $db = Database::connect();
        $stmt = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmt->execute([$username]);
        $account = $stmt->fetch();

        if (!$account) {
            Router::json(['error' => 'Actor no encontrado'], 404);
            return;
        }

        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $followersUrl = "$proto://$domain/users/$username/followers";

        // Obtener todos los seguidores aceptados
        $stmtFollowers = $db->prepare("
            SELECT a.* 
            FROM follows f
            JOIN accounts a ON f.account_id = a.id
            WHERE f.target_account_id = ? AND f.status = 'accepted'
        ");
        $stmtFollowers->execute([$account['id']]);
        $rows = $stmtFollowers->fetchAll();

        $items = [];
        foreach ($rows as $row) {
            if ($row['domain'] === null) {
                $items[] = "$proto://$domain/users/{$row['username']}";
            } else {
                $items[] = !empty($row['inbox_url']) ? preg_replace('/\/inbox\/?$/i', '', $row['inbox_url']) : "https://{$row['domain']}/users/{$row['username']}";
            }
        }

        header('Content-Type: application/activity+json; charset=utf-8');
        echo json_encode([
            '@context' => 'https://www.w3.org/ns/activitystreams',
            'id' => $followersUrl,
            'type' => 'OrderedCollection',
            'totalItems' => count($items),
            'first' => [
                'id' => $followersUrl . '?page=1',
                'type' => 'OrderedCollectionPage',
                'totalItems' => count($items),
                'partOf' => $followersUrl,
                'orderedItems' => $items
            ]
        ], JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
        exit;
    }

    /**
     * Endpoint de Siguiendo: /users/{username}/following
     */
    public static function getFollowing(array $params): void {
        $username = $params['username'] ?? '';
        $db = Database::connect();
        $stmt = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmt->execute([$username]);
        $account = $stmt->fetch();

        if (!$account) {
            Router::json(['error' => 'Actor no encontrado'], 404);
            return;
        }

        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $followingUrl = "$proto://$domain/users/$username/following";

        // Obtener todas las cuentas seguidas aceptadas
        $stmtFollowing = $db->prepare("
            SELECT a.* 
            FROM follows f
            JOIN accounts a ON f.target_account_id = a.id
            WHERE f.account_id = ? AND f.status = 'accepted'
        ");
        $stmtFollowing->execute([$account['id']]);
        $rows = $stmtFollowing->fetchAll();

        $items = [];
        foreach ($rows as $row) {
            if ($row['domain'] === null) {
                $items[] = "$proto://$domain/users/{$row['username']}";
            } else {
                $items[] = !empty($row['inbox_url']) ? preg_replace('/\/inbox\/?$/i', '', $row['inbox_url']) : "https://{$row['domain']}/users/{$row['username']}";
            }
        }

        header('Content-Type: application/activity+json; charset=utf-8');
        echo json_encode([
            '@context' => 'https://www.w3.org/ns/activitystreams',
            'id' => $followingUrl,
            'type' => 'OrderedCollection',
            'totalItems' => count($items),
            'first' => [
                'id' => $followingUrl . '?page=1',
                'type' => 'OrderedCollectionPage',
                'totalItems' => count($items),
                'partOf' => $followingUrl,
                'orderedItems' => $items
            ]
        ], JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
        exit;
    }

    /**
     * Endpoint de Status individual: /users/{username}/statuses/{id}
     */
    public static function getStatus(array $params): void {
        $username = $params['username'] ?? '';
        $id = $params['id'] ?? '';

        $db = Database::connect();
        
        // 1. Obtener la cuenta local
        $stmtAcc = $db->prepare("SELECT * FROM accounts WHERE username = ? AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmtAcc->execute([$username]);
        $account = $stmtAcc->fetch();
        if (!$account) {
            Router::json(['error' => 'Actor no encontrado'], 404);
            return;
        }

        // 2. Obtener la publicación por URI o coincidencia parcial
        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $uri = "$proto://$domain/users/$username/statuses/$id";

        $stmtStatus = $db->prepare("SELECT * FROM statuses WHERE account_id = ? AND (uri = ? OR uri LIKE ?) LIMIT 1");
        $stmtStatus->execute([$account['id'], $uri, "%/statuses/$id"]);
        $status = $stmtStatus->fetch();

        if (!$status) {
            Router::json(['error' => 'Publicación no encontrada'], 404);
            return;
        }

        $visibility = $status['visibility'] ?? 'public';
        $to = [];
        $cc = [];
        if ($visibility === 'public') {
            $to[] = 'https://www.w3.org/ns/activitystreams#Public';
            $cc[] = "$proto://$domain/users/$username/followers";
        } else { // unlisted
            $to[] = "$proto://$domain/users/$username/followers";
            $cc[] = 'https://www.w3.org/ns/activitystreams#Public';
        }

        $isRemote = !empty($status['domain']);
        $htmlContent = ($isRemote || str_contains($status['content'], '<p>')) 
            ? $status['content'] 
            : \KutSocial\Controllers\MastodonApiController::formatLocalContentToHtml($status['content'], $domain, $db, $proto);

        $note = [
            '@context' => 'https://www.w3.org/ns/activitystreams',
            'id' => $status['uri'],
            'type' => 'Note',
            'attributedTo' => "$proto://$domain/users/$username",
            'content' => $htmlContent,
            'published' => date('c', strtotime($status['created_at'])),
            'to' => $to,
            'cc' => $cc
        ];

        $apTags = \KutSocial\Controllers\MastodonApiController::extractActivityPubTagsFromRawContent($status['content'], $domain, $db, $proto);
        if (!empty($apTags)) {
            $note['tag'] = $apTags;
        }

        if (!empty($status['reblog_of_id'])) {
            $stmtQuoteUri = $db->prepare("SELECT uri FROM statuses WHERE id = ? LIMIT 1");
            $stmtQuoteUri->execute([$status['reblog_of_id']]);
            $quoteUri = $stmtQuoteUri->fetchColumn();
            if ($quoteUri) {
                $note['quoteUrl'] = $quoteUri;
            }
        }

        if (!empty($status['media_attachments'])) {
            $dbMedia = json_decode($status['media_attachments'], true);
            if (is_array($dbMedia)) {
                $attachmentsList = [];
                foreach ($dbMedia as $att) {
                    $attachmentsList[] = [
                        'type' => 'Document',
                        'mediaType' => self::getMimeTypeFromUrl($att['url']),
                        'url' => $att['url'],
                        'name' => !empty($att['description']) ? $att['description'] : null
                    ];
                }
                if (!empty($attachmentsList)) {
                    $note['attachment'] = $attachmentsList;
                }
            }
        }

        header('Content-Type: application/activity+json; charset=utf-8');
        echo json_encode($note, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
        exit;
    }

    /**
     * Envía una petición GET firmada mediante HTTP Signatures a un servidor remoto.
     */
    /**
     * Realiza una petición GET simple con cabeceras ActivityPub y seguimiento de redirecciones.
     */
    public static function executeSimpleGet(string $url): ?string {
        if (!\KutSocial\SecurityHelper::isSafeExternalUrl($url)) {
            self::log("executeSimpleGet: URL bloqueada por política SSRF: $url");
            return null;
        }
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $ch = curl_init($url);
        curl_setopt_array($ch, [
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_HTTPHEADER => [
                "Accept: application/activity+json, application/ld+json",
                "User-Agent: KutSocial/1.0; (+https://$domain)"
            ],
            CURLOPT_CONNECTTIMEOUT => 3,
            CURLOPT_TIMEOUT => 10,
            CURLOPT_FOLLOWLOCATION => false,
            CURLOPT_SSL_VERIFYPEER => \KutSocial\Database::verifySsl(),
            CURLOPT_SSL_VERIFYHOST => \KutSocial\Database::verifySsl() ? 2 : 0
        ]);
        $resp = curl_exec($ch);
        $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
        curl_close($ch);

        if ($httpCode === 200 && $resp) {
            return $resp;
        }
        return null;
    }

    /**
     * Realiza una petición GET firmada con HTTP Signature (RSA SHA256).
     * Si la instancia responde con redirección, re-firma para la nueva ruta.
     * Si falla, recurre a executeSimpleGet como fallback.
     */
    public static function executeSignedGet(string $url, int $redirectDepth = 0): ?string {
        if (!\KutSocial\SecurityHelper::isSafeExternalUrl($url)) {
            self::log("executeSignedGet: URL bloqueada por política SSRF: $url");
            return null;
        }
        if ($redirectDepth > 3) {
            return self::executeSimpleGet($url);
        }

        $db = Database::connect();
        
        // 1. Obtener una clave privada local para firmar
        $stmt = $db->prepare("SELECT id, username, private_key FROM accounts WHERE private_key IS NOT NULL AND (domain IS NULL OR domain = '') LIMIT 1");
        $stmt->execute();
        $account = $stmt->fetch();
        if (!$account || empty($account['private_key'])) {
            self::log("executeSignedGet: No se encontró cuenta local con clave privada para firmar, usando GET simple.");
            return self::executeSimpleGet($url);
        }

        $u = parse_url($url);
        if (empty($u['host'])) {
            return null;
        }

        $privateKey = $account['private_key'];
        $proto = (isset($_SERVER['HTTPS']) && $_SERVER['HTTPS'] === 'on') ? 'https' : 'http';
        $domain = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $keyId = "$proto://$domain/users/{$account['username']}#main-key";

        $date = gmdate('D, d M Y H:i:s') . ' GMT';
        $path = empty($u['path']) ? '/' : $u['path'];
        if (!empty($u['query'])) {
            $path .= '?' . $u['query'];
        }

        // String a firmar (GET)
        $signingString = "(request-target): get $path\nhost: {$u['host']}\ndate: $date";
        
        $sig = '';
        if (!openssl_sign($signingString, $sig, $privateKey, OPENSSL_ALGO_SHA256)) {
            self::log("executeSignedGet: Error al firmar la petición RSA.");
            return self::executeSimpleGet($url);
        }

        $sigHeader = sprintf(
            'keyId="%s",algorithm="rsa-sha256",headers="(request-target) host date",signature="%s"',
            $keyId,
            base64_encode($sig)
        );

        $ch = curl_init($url);
        curl_setopt_array($ch, [
            CURLOPT_HTTPHEADER => [
                "Host: {$u['host']}",
                "Date: $date",
                "Signature: $sigHeader",
                "Accept: application/activity+json, application/ld+json",
                "User-Agent: KutSocial/1.0; (+https://$domain)"
            ],
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_HEADER => true,
            CURLOPT_CONNECTTIMEOUT => 3,
            CURLOPT_TIMEOUT => 8,
            CURLOPT_FOLLOWLOCATION => false, // Gestionamos redirección manualmente para re-firmar correctamente
            CURLOPT_SSL_VERIFYPEER => \KutSocial\Database::verifySsl(),
            CURLOPT_SSL_VERIFYHOST => \KutSocial\Database::verifySsl() ? 2 : 0
        ]);

        $rawResponse = curl_exec($ch);
        $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
        $headerSize = curl_getinfo($ch, CURLINFO_HEADER_SIZE);
        $redirectUrl = curl_getinfo($ch, CURLINFO_REDIRECT_URL);
        curl_close($ch);

        // Si es una redirección HTTP, re-firmar hacia la nueva URL
        if (in_array($httpCode, [301, 302, 303, 307, 308]) && !empty($redirectUrl)) {
            return self::executeSignedGet($redirectUrl, $redirectDepth + 1);
        }

        $body = $rawResponse ? substr($rawResponse, $headerSize) : null;

        if ($httpCode === 200 && $body) {
            return $body;
        }

        self::log("executeSignedGet falló con HTTP $httpCode para $url. Intentando executeSimpleGet...");
        return self::executeSimpleGet($url);
    }

    /**
     * Resuelve dinámicamente la ascendencia (ancestros) de una publicación remota.
     */
    public static function resolveAncestorsForStatus(int $statusId, int $depth = 0): void {
        if ($depth > 15) {
            return;
        }

        $db = Database::connect();
        $stmt = $db->prepare("SELECT id, uri, in_reply_to_id FROM statuses WHERE id = ?");
        $stmt->execute([$statusId]);
        $status = $stmt->fetch();
        if (!$status) {
            return;
        }

        // Si ya tiene un in_reply_to_id local, comprobamos recursivamente ese padre
        if (!empty($status['in_reply_to_id'])) {
            self::resolveAncestorsForStatus((int)$status['in_reply_to_id'], $depth + 1);
            return;
        }

        // Si no tiene in_reply_to_id, pero es una publicación remota,
        // intentamos obtener su JSON para buscar el campo inReplyTo
        $uri = $status['uri'];
        if (str_starts_with($uri, 'http://') || str_starts_with($uri, 'https://')) {
            $u = parse_url($uri);
            $localDomain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            if (!empty($u['host']) && strtolower($u['host']) !== strtolower($localDomain)) {
                try {
                    $resp = self::executeSignedGet($uri);
                    if ($resp) {
                        $json = json_decode($resp, true);
                        if ($json) {
                            if (isset($json['type']) && ($json['type'] === 'Create' || $json['type'] === 'Announce') && isset($json['object'])) {
                                $object = $json['object'];
                            } else {
                                $object = $json;
                            }

                            $inReplyToUri = $object['inReplyTo'] ?? null;
                            if (is_array($inReplyToUri)) {
                                $inReplyToUri = $inReplyToUri['id'] ?? $inReplyToUri[0] ?? null;
                            }
                            if ($inReplyToUri && is_string($inReplyToUri)) {
                                $parentStatusId = self::fetchAndRegisterRemoteStatus($inReplyToUri);
                                if ($parentStatusId) {
                                    $stmtUpdate = $db->prepare("UPDATE statuses SET in_reply_to_id = ? WHERE id = ?");
                                    $stmtUpdate->execute([$parentStatusId, $statusId]);

                                    self::resolveAncestorsForStatus($parentStatusId, $depth + 1);
                                }
                            }
                        }
                    }
                } catch (\Exception $e) {
                    self::log("Error en resolveAncestorsForStatus para status $statusId: " . $e->getMessage());
                }
            }
        }
    }

    /**
     * Resuelve dinámicamente los descendientes (respuestas) de una publicación remota.
     */
    public static function resolveDescendantsForStatus(int $statusId): void {
        $db = Database::connect();
        $stmt = $db->prepare("SELECT uri FROM statuses WHERE id = ?");
        $stmt->execute([$statusId]);
        $uri = $stmt->fetchColumn();
        if (!$uri) {
            return;
        }

        if (str_starts_with($uri, 'http://') || str_starts_with($uri, 'https://')) {
            $u = parse_url($uri);
            $localDomain = $_SERVER['HTTP_HOST'] ?? 'localhost';
            if (!empty($u['host']) && strtolower($u['host']) !== strtolower($localDomain)) {
                try {
                    $resp = self::executeSignedGet($uri);
                    if (!$resp) {
                        return;
                    }
                    $json = json_decode($resp, true);
                    if (!$json) {
                        return;
                    }
                    if (isset($json['type']) && ($json['type'] === 'Create' || $json['type'] === 'Announce') && isset($json['object'])) {
                        $object = $json['object'];
                    } else {
                        $object = $json;
                    }

                    $repliesCol = $object['replies'] ?? null;
                    if ($repliesCol) {
                        $repliesUrl = null;
                        $items = [];
                        if (is_string($repliesCol)) {
                            $repliesUrl = $repliesCol;
                        } elseif (is_array($repliesCol)) {
                            $repliesUrl = $repliesCol['id'] ?? null;
                            if (isset($repliesCol['first'])) {
                                if (is_array($repliesCol['first'])) {
                                    $items = $repliesCol['first']['items'] ?? [];
                                } elseif (is_string($repliesCol['first'])) {
                                    $pageResp = self::executeSignedGet($repliesCol['first']);
                                    if ($pageResp) {
                                        $pageJson = json_decode($pageResp, true);
                                        if ($pageJson) {
                                            $items = $pageJson['items'] ?? $pageJson['orderedItems'] ?? [];
                                        }
                                    }
                                }
                            }
                        }

                        if (empty($items) && $repliesUrl) {
                            $pageResp = self::executeSignedGet($repliesUrl);
                            if ($pageResp) {
                                $pageJson = json_decode($pageResp, true);
                                if ($pageJson) {
                                    $items = $pageJson['items'] ?? $pageJson['orderedItems'] ?? [];
                                    if (empty($items) && isset($pageJson['first'])) {
                                        $firstPage = $pageJson['first'];
                                        if (is_string($firstPage)) {
                                            $firstPageResp = self::executeSignedGet($firstPage);
                                            if ($firstPageResp) {
                                                $firstPageJson = json_decode($firstPageResp, true);
                                                if ($firstPageJson) {
                                                    $items = $firstPageJson['items'] ?? $firstPageJson['orderedItems'] ?? [];
                                                }
                                            }
                                        } elseif (is_array($firstPage)) {
                                            $items = $firstPage['items'] ?? $firstPage['orderedItems'] ?? [];
                                        }
                                    }
                                }
                            }
                        }

                        if (!empty($items)) {
                            foreach ($items as $replyItem) {
                                $replyUri = null;
                                if (is_string($replyItem)) {
                                    $replyUri = $replyItem;
                                } elseif (is_array($replyItem)) {
                                    $replyUri = $replyItem['id'] ?? $replyItem['uri'] ?? null;
                                }
                                if ($replyUri) {
                                    $replyId = self::fetchAndRegisterRemoteStatus($replyUri);
                                    if ($replyId) {
                                        $stmtUpdate = $db->prepare("UPDATE statuses SET in_reply_to_id = ? WHERE id = ? AND (in_reply_to_id IS NULL OR in_reply_to_id != ?)");
                                        $stmtUpdate->execute([$statusId, $replyId, $statusId]);
                                    }
                                }
                            }
                        }
                    }
                } catch (\Exception $e) {
                    self::log("Error en resolveDescendantsForStatus para status $statusId: " . $e->getMessage());
                }
            }
        }
    }

    public static function getMimeTypeFromUrl(string $url): string {
        $path = parse_url($url, PHP_URL_PATH) ?: $url;
        $ext = strtolower(pathinfo($path, PATHINFO_EXTENSION));
        switch ($ext) {
            case 'jpg':
            case 'jpeg':
                return 'image/jpeg';
            case 'png':
                return 'image/png';
            case 'gif':
                return 'image/gif';
            case 'webp':
                return 'image/webp';
            case 'svg':
                return 'image/svg+xml';
            case 'mp4':
                return 'video/mp4';
            case 'webm':
                return 'video/webm';
            case 'ogv':
                return 'video/ogg';
            case 'mov':
                return 'video/quicktime';
            case 'm4v':
                return 'video/x-m4v';
            case 'mp3':
                return 'audio/mpeg';
            case 'ogg':
                return 'audio/ogg';
            case 'wav':
                return 'audio/wav';
            case 'm4a':
                return 'audio/x-m4a';
            case 'aac':
                return 'audio/aac';
            default:
                return 'image/jpeg'; // fallback
        }
    }

    /**
     * Escribe un mensaje en el archivo de registro de ActivityPub
     */
    /**
     * Log de depuración: solo escribe si la opción 'debug_log' = '1' (por defecto desactivado).
     */
    public static function debugLog(string $message): void {
        static $enabled = null;
        if ($enabled === null) {
            $enabled = false;
            try {
                $st = Database::connect()->prepare("SELECT value FROM options WHERE options.key = 'debug_log' LIMIT 1");
                $st->execute();
                $enabled = ($st->fetchColumn() === '1');
            } catch (\Throwable $e) {
                $enabled = false;
            }
        }
        if ($enabled) {
            self::log($message);
        }
    }

    public static function log(string $message): void {
        $logFile = dirname(Database::getDbPath()) . '/activitypub.log';
        if (@filesize($logFile) > 20 * 1024 * 1024) {
            @file_put_contents($logFile, '');
        }
        $timestamp = date('Y-m-d H:i:s');
        @file_put_contents($logFile, "[$timestamp] $message\n", FILE_APPEND);
    }
}
