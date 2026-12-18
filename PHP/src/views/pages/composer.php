<!-- Composer para publicar / responder -->
<div class="composer-card">
    <!-- Barra superior para Modo sin distracción (Zen Mode) -->
    <div class="composer-zen-topbar" style="display: none;">
        <div class="composer-zen-title">
            <span class="material-icons-outlined" style="font-size: 20px; color: var(--primary);">edit_note</span>
            <span style="font-weight: 600; font-size: 15px;"><?= __('composer_distraction_free') ?></span>
            <span class="composer-zen-badge">ESC</span>
        </div>
        <div style="display: flex; align-items: center; gap: 10px;">
            <span id="composer-zen-stats" style="font-size: 13px; color: var(--text-muted);"></span>
            <button type="button" class="composer-tool-btn composer-zen-close-btn" onclick="toggleComposerZen()" title="<?= __('composer_exit_distraction_free') ?>" style="width: 32px; height: 32px;">
                <span class="material-icons-outlined" style="font-size: 20px;">close_fullscreen</span>
            </button>
        </div>
    </div>

    <!-- Contexto: Respuesta / Edición -->
    <div id="composer-context" class="composer-context-bar" style="display: none;">
        <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
            <div style="display: flex; align-items: center; gap: 6px;">
                <span class="material-icons-outlined" id="composer-context-icon" style="font-size: 16px; color: var(--primary);">reply</span>
                <span id="composer-context-text" style="font-weight: 500;"><?= __('composer_replying_to') ?>:</span>
            </div>
            <button class="composer-context-close" onclick="cancelComposerContext()" title="<?= __('cancel') ?>">✕</button>
        </div>
        <!-- Participantes de la respuesta (chips interactivos) -->
        <div id="composer-reply-participants" class="reply-participants-wrapper" style="display: none;"></div>
    </div>

    <!-- Input de Advertencia de Contenido (Content Warning) -->
    <div id="composer-cw-container" class="cw-input-container" style="display: none;">
        <input type="text" id="composer-cw-text" class="cw-textarea" style="height: 36px; padding: 6px 12px; margin-bottom: 8px;" placeholder="<?= __('composer_cw_placeholder') ?>">
    </div>

    <!-- Barra móvil estilo Mastodon (visibilidad + idioma arriba del editor) -->
    <div class="m5-mobile-composer-meta" id="m5-mobile-composer-meta" hidden></div>

    <div class="composer-header" style="position: relative;">
        <img id="composer-avatar" class="user-avatar" src="<?= htmlspecialchars($localUser['avatar'] ?: '/assets/default-avatar.png') ?>" alt="Avatar">
        <textarea id="composer-text" class="composer-textarea" placeholder="<?= __('composer_placeholder') ?>" maxlength="500" oninput="updateCharCount()"></textarea>
        <!-- Autocomplete dropdown suggestions -->
        <div id="composer-autocomplete" class="autocomplete-suggestions" style="display: none;"></div>
    </div>

    <!-- Previsualización de Imágenes Subidas -->
    <div id="composer-media-preview" style="display: flex; gap: 8px; flex-wrap: wrap; margin: 0 12px 8px 12px;"></div>
    <input type="file" id="composer-file-input" style="display: none;" accept="image/*,video/*,audio/*" multiple onchange="handleComposerFileUpload()">

    <!-- Creador de Encuestas -->
    <div id="composer-poll-container" style="display: none; background: var(--surface-subtle); border: 1px solid var(--border-color); padding: 15px; border-radius: 10px; margin: 0 12px 12px 12px;">
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px;">
            <span style="font-size: 13.5px; font-weight: 600; color: var(--text-muted);"><?= __('composer_poll') ?></span>
            <span onclick="closeComposerPoll()" style="color:var(--text-muted); cursor:pointer; font-size:14px; user-select:none; padding: 2px 6px;">✕</span>
        </div>
        <div id="poll-options-inputs" style="display: flex; flex-direction: column; gap: 8px;">
            <input type="text" class="poll-option-field" placeholder="<?= __('composer_poll_option') ?> 1" maxlength="25" style="padding:8px;">
            <input type="text" class="poll-option-field" placeholder="<?= __('composer_poll_option') ?> 2" maxlength="25" style="padding:8px;">
        </div>
        <div style="display: flex; justify-content: space-between; align-items: center; margin-top: 10px;">
            <span onclick="addPollOptionField()" style="font-size: 12.5px; color: var(--primary-text); cursor:pointer; font-weight:600; user-select:none; padding: 4px 0;">➕ <?= __('composer_poll_add') ?></span>
            <select id="poll-expires-in" style="width: 120px; height: 32px; padding: 4px 8px; font-size: 12.5px; background: var(--input-bg); border: 1px solid var(--border-color); border-radius: 6px; color: var(--text-color); cursor: pointer; outline: none;">
                <option value="3600">1 <?= \KutSocial\I18n::getLang() === 'en' ? 'hour' : 'hora' ?></option>
                <option value="86400" selected>1 <?= \KutSocial\I18n::getLang() === 'en' ? 'day' : 'día' ?></option>
                <option value="604800">1 <?= \KutSocial\I18n::getLang() === 'en' ? 'week' : 'semana' ?></option>
            </select>
        </div>
    </div>

    <!-- Selector Flotante de Emojis -->
    <div id="emoji-picker-container" style="display: none; position: absolute; background: var(--menu-bg); border: 1px solid var(--border-color); border-radius: 10px; padding: 12px; width: 230px; box-shadow: 0 10px 25px var(--shadow-color); z-index: 1000;">
        <div id="emoji-picker-grid" style="display: grid; grid-template-columns: repeat(6, 1fr); gap: 6px; max-height: 120px; overflow-y: auto;">
            <!-- Emojis inyectados por JS -->
        </div>
    </div>

    <div class="composer-toolbar">
        <div class="composer-tools">
            <!-- Botón Subir Imagen / Multimedia -->
            <button class="composer-tool-btn" onclick="document.getElementById('composer-file-input').click()" title="<?= __('composer_attach_media') ?>">
                <span class="material-icons-outlined">image</span>
            </button>
            <!-- Botón Crear Encuesta -->
            <button class="composer-tool-btn" onclick="toggleComposerPoll()" title="<?= __('composer_poll') ?>">
                <span class="material-icons-outlined">poll</span>
            </button>
            <!-- Botón Content Warning (CW) -->
            <button id="composer-cw-btn" class="composer-tool-btn" onclick="toggleComposerCW()" title="<?= __('composer_cw') ?>">
                <span class="material-icons-outlined">warning_amber</span>
            </button>
            <!-- Botón Emojis -->
            <button id="emoji-picker-btn" class="composer-tool-btn" onclick="toggleEmojiPicker(event)" title="<?= __('composer_emoji') ?>">
                <span class="material-icons-outlined">sentiment_satisfied_alt</span>
            </button>
            <!-- Botón GIF -->
            <button id="gif-picker-btn" class="composer-tool-btn" onclick="openGifModal()" title="GIF">
                <span class="material-icons-outlined" style="font-size: 26px;">gif_box</span>
            </button>
            <!-- Selector de Visibilidad (píldora desplegable estilo Mastodon 5.0) -->
            <div class="m5-vis-wrap" id="composer-visibility-wrap">
                <select id="composer-visibility" class="m5-vis-native" tabindex="-1" aria-hidden="true">
                    <option value="public"><?= __('m5_vis_public', 'Público') ?></option>
                    <option value="unlisted"><?= __('m5_vis_unlisted', 'Público discreto') ?></option>
                    <option value="private"><?= __('m5_vis_private', 'Solo seguidores') ?></option>
                    <option value="direct"><?= __('m5_vis_direct', 'Solo mencionados') ?></option>
                </select>
                <button type="button" class="m5-vis-pill" id="composer-visibility-pill" onclick="toggleM5VisibilityMenu(event)" aria-haspopup="listbox" aria-expanded="false" aria-controls="composer-visibility-menu" title="<?= __('m5_vis_choose', 'Cambiar visibilidad') ?>">
                    <span class="material-icons-outlined" id="composer-visibility-icon" aria-hidden="true">public</span>
                    <span class="m5-vis-label" id="composer-visibility-label"><?= __('m5_vis_public', 'Público') ?></span>
                    <span class="material-icons-outlined m5-vis-caret" aria-hidden="true">expand_more</span>
                </button>
                <div class="m5-vis-menu" id="composer-visibility-menu" role="listbox" aria-label="<?= __('m5_vis_choose', 'Cambiar visibilidad') ?>" hidden>
                    <?php foreach ([
                        ['public', 'public', 'm5_vis_public', 'Público', 'm5_vis_public_desc', 'Cualquier persona, dentro y fuera de Mastodon'],
                        ['unlisted', 'lock_open', 'm5_vis_unlisted', 'Público discreto', 'm5_vis_unlisted_desc', 'Visible para todos, pero fuera de tendencias, hashtags y líneas públicas'],
                        ['private', 'lock', 'm5_vis_private', 'Solo seguidores', 'm5_vis_private_desc', 'Solo las personas que te siguen'],
                        ['direct', 'mail', 'm5_vis_direct', 'Solo mencionados', 'm5_vis_direct_desc', 'Solo las cuentas mencionadas en la publicación'],
                    ] as $m5Vis): ?>
                    <button type="button" class="m5-vis-option" role="option" data-value="<?= $m5Vis[0] ?>" aria-selected="<?= $m5Vis[0] === 'public' ? 'true' : 'false' ?>" onclick="m5SelectVisibility('<?= $m5Vis[0] ?>')">
                        <span class="material-icons-outlined m5-vis-option-icon" aria-hidden="true"><?= $m5Vis[1] ?></span>
                        <span class="m5-vis-option-text">
                            <span class="m5-vis-option-title"><?= __($m5Vis[2], $m5Vis[3]) ?></span>
                            <span class="m5-vis-option-desc"><?= __($m5Vis[4], $m5Vis[5]) ?></span>
                        </span>
                        <span class="material-icons-outlined m5-vis-option-check" aria-hidden="true">check</span>
                    </button>
                    <?php endforeach; ?>
                </div>
            </div>
            <!-- Selector de Idioma -->
            <div class="composer-select-wrapper" id="composer-language-wrap" title="<?= __('language') ?>">
                <select id="composer-language" onchange="m5SyncLanguagePill()">
                    <option value="es">🇪🇸 <?= __('spanish') ?></option>
                    <option value="en">🇺🇸 <?= __('english') ?></option>
                </select>
                <span class="material-icons-outlined">translate</span>
                <span class="m5-lang-code" id="composer-language-code">ES</span>
            </div>
            <!-- Botón Modo Sin Distracción -->
            <button type="button" id="composer-zen-btn" class="composer-tool-btn" onclick="toggleComposerZen()" title="<?= __('composer_distraction_free') ?>">
                <span class="material-icons-outlined" id="composer-zen-icon">open_in_full</span>
            </button>
        </div>
        <div style="display: flex; align-items: center; gap: 12px;">
            <span id="char-count" class="char-counter">500</span>
            <button class="btn-publish" id="composer-submit-btn" onclick="publishToot()"><?= __('composer_publish') ?></button>
        </div>
    </div>
</div>
