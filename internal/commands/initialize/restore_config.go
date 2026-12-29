package initialize

// Apply only to a newly imported database. Leave add-on records in place so
// the customer can reinstall compatible versions of their extensions later.
// Two-step methods that need the internet or the live site's hostname can't
// work in the copy. Without one, XenForo accepts the password alone.
// The live site's mail settings are replaced here because XenForo drops config
// overrides whenever it rebuilds its options. They would send real email, and
// delete messages from the site's bounce and unsubscribe mailboxes. Cloud also
// runs jobs from the server, but only visits can run them in the copy.
const localizeSQL = `
UPDATE xf_addon SET active = 0 WHERE addon_id NOT IN ('XF', 'XFRM', 'XFMG');
DELETE FROM xf_job;
DELETE FROM xf_data_registry WHERE data_key IN ('addOnsComposer', 'classExtensions', 'codeEventListeners');
DELETE FROM xf_session;
DELETE FROM xf_session_admin;
DELETE FROM xf_session_install;
DELETE FROM xf_user_remember;
DELETE FROM xf_user_tfa_trusted;
DELETE FROM xf_user_tfa WHERE provider_id NOT IN ('totp', 'email', 'backup');
DELETE FROM xf_user_push_subscription;
DELETE FROM xf_oauth_token;
DELETE FROM xf_oauth_refresh_token;
DELETE FROM xf_oauth_code;
UPDATE xf_api_key SET active = 0;
UPDATE xf_webhook SET active = 0;
UPDATE xf_cron_entry SET active = 0;
UPDATE xf_option SET option_value = '{"emailTransport":"smtp","smtpHost":"mailpit","smtpPort":1025,"smtpAuth":"login","smtpLoginUsername":"xf","smtpLoginPassword":"password","smtpSsl":false}' WHERE option_id = 'emailTransport';
UPDATE xf_option SET option_value = default_value WHERE option_id IN ('emailBounceHandler', 'emailUnsubscribeHandler', 'jobRunTrigger');
SELECT addon_id,version_id FROM xf_addon WHERE addon_id IN ('XF','XFMG','XFRM','XFES') ORDER BY addon_id;
`

const restoreConfig = `<?php
$config['enableLivePayments'] = false;
$config['enableListeners'] = !getenv('XF_RESTORING');
$localUrl = __DIR__ . '/cloud-url.txt';
if (!is_file($localUrl) && PHP_SAPI !== 'cli')
{
    http_response_code(503);
    exit;
}
$c->extend('options', function ($options) use ($localUrl)
{
    $options['boardUrl'] = is_file($localUrl) ? trim(file_get_contents($localUrl)) : 'http://localhost';
    $options['boardUrlCanonical'] = false;
    $options['useFriendlyUrls'] = true;
    return $options;
});
`

const rebuildPHP = `
require 'src/XF.php';
XF::start(getcwd());
$app = XF::setupApp('XF\Cli\App');
(new XF\Install\Helper($app))->updateVersion();
XF::repository(XF\Repository\CodeEventListenerRepository::class)->rebuildListenerCache();
XF::repository(XF\Repository\ClassExtensionRepository::class)->rebuildExtensionCache();
XF::repository(XF\Repository\WebhookRepository::class)->rebuildWebhookCache();
XF::repository(XF\Repository\RouteRepository::class)->rebuildRouteCaches();
XF::repository(XF\Repository\OptionRepository::class)->rebuildOptionCache();
XF\Util\File::writeInstallLock();
echo "ready";
`

// The config override alone isn't enough, for the same reason as the mail
// settings: email sent after a rebuild would link to the live site.
const saveURLPHP = `
require 'src/XF.php';
XF::start(getcwd());
XF::setupApp('XF\Cli\App');
XF::repository(XF\Repository\OptionRepository::class)->updateOption('boardUrl', getenv('XF_SITE_URL'));
echo "ready";
`
