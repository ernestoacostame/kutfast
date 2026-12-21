<div class="login-wrap">
  <div class="login-brand-icon fade">
    <svg width="42" height="42" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="color:var(--accent)">
      <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/>
      <path d="M19 10v2a7 7 0 0 1-14 0v-2"/>
      <line x1="12" y1="19" x2="12" y2="22"/>
    </svg>
  </div>
  <div class="login-mark fade">KUT<span>FAST</span></div>
  <p class="login-sub fade">Transmisión Rápida &middot; KutStudio</p>
  <div class="login-box fade">
    <form method="POST" action="index.php?page=login" class="login-card">
      <input type="hidden" name="csrf_token" value="<?= htmlspecialchars($csrfToken) ?>">
      <?php
        $defaultKutpodUrl = $_POST['kutpod_url'] ?? $_SESSION['kutpod_url'] ?? (defined('KUTPOD_URL') && KUTPOD_URL !== 'https://pod.example.com' ? KUTPOD_URL : '');
      ?>
      <?php if (!empty($requiresTotp)): ?>
        <input type="hidden" name="kutpod_url" value="<?= htmlspecialchars($defaultKutpodUrl) ?>">
        <input type="hidden" name="user" value="<?= htmlspecialchars($_POST['user'] ?? '') ?>">
        <input type="hidden" name="password" value="<?= htmlspecialchars($_POST['password'] ?? '') ?>">
        <p style="font-size:0.85rem; color:var(--text-muted, #94a3b8); margin:0 0 1rem 0; text-align:center;">
          Tu cuenta de KutPod tiene <strong>2FA (TOTP)</strong> activado. Ingresa el código de 6 dígitos de tu app de autenticación.
        </p>
        <div class="field">
          <label for="totp_code">Código de verificación (2FA / TOTP)</label>
          <input type="text" id="totp_code" name="totp_code" inputmode="numeric" pattern="[0-9]*" maxlength="8"
                 placeholder="000000" required autofocus autocomplete="one-time-code"
                 style="text-align:center; letter-spacing:0.25em; font-size:1.1rem;">
        </div>
        <button type="submit" class="btn btn-primary btn-full" style="margin-top:1.2rem">Verificar y Entrar</button>
        <div style="text-align:center; margin-top:0.85rem;">
          <a href="index.php?page=login" style="font-size:0.8rem; color:var(--text-muted, #94a3b8); text-decoration:none;">← Usar otra cuenta</a>
        </div>
      <?php else: ?>
        <div class="field">
          <label for="kutpod_url">Servidor KutPod</label>
          <input type="url" id="kutpod_url" name="kutpod_url" value="<?= htmlspecialchars($defaultKutpodUrl) ?>" placeholder="https://pod.tudominio.com" required autocomplete="url">
        </div>
        <div class="field">
          <label for="user">Usuario o Email</label>
          <input type="text" id="user" name="user" value="<?= htmlspecialchars($_POST['user'] ?? '') ?>" autofocus placeholder="tu@email.com" required autocomplete="username">
        </div>
        <div class="field">
          <label for="password">Contraseña</label>
          <input type="password" id="password" name="password" placeholder="••••••••" required autocomplete="current-password">
        </div>
        <button type="submit" class="btn btn-primary btn-full" style="margin-top:1.2rem">Iniciar Sesión</button>
      <?php endif; ?>
    </form>
  </div>
</div>
