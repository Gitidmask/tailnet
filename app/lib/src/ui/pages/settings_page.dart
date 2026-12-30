import 'dart:async';

import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path/path.dart' as p;
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/preferences_controller.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/admin_password_dialog.dart';
import 'package:tailnet/src/ui/widgets/common.dart';
import 'package:tailnet/src/ui/widgets/option_picker.dart';

class _Feedback {
  const _Feedback(this.message, this.level) : nearActions = false;

  const _Feedback.success(this.message, {this.nearActions = false})
    : level = NoticeLevel.success;

  const _Feedback.error(this.message, {this.nearActions = false})
    : level = NoticeLevel.error;

  const _Feedback.info(this.message, {this.nearActions = false})
    : level = NoticeLevel.info;

  final String message;
  final NoticeLevel level;
  final bool nearActions;
}

class _ForwardDraft {
  _ForwardDraft({String listen = '', String target = ''})
    : listen = TextEditingController(text: listen),
      target = TextEditingController(text: target);

  final TextEditingController listen;
  final TextEditingController target;

  void dispose() {
    listen.dispose();
    target.dispose();
  }
}

class SettingsPage extends ConsumerStatefulWidget {
  const SettingsPage({super.key});

  @override
  ConsumerState<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends ConsumerState<SettingsPage> {
  late Config _snapshot;
  SecretPresence _snapshotSecrets = const SecretPresence();
  late String _interfaceName;
  late TextEditingController _listenAddr;
  late TextEditingController _hostname;
  late TextEditingController _authKey;
  late TextEditingController _controlUrl;
  late TextEditingController _exitNode;
  late TextEditingController _proxyUsername;
  late TextEditingController _proxyPassword;
  late TextEditingController _proxyPasswordFile;
  late bool _acceptRoutes;
  late bool _allowPublic;
  late bool _ephemeral;
  late bool _exitNodeAllowLanAccess;
  late bool _proxyAuthEnabled;
  late List<_ForwardDraft> _forwards;
  List<String?> _forwardListenErrors = const [];
  List<String?> _forwardTargetErrors = const [];
  ProxyAuthValidation _proxyAuthValidation = const ProxyAuthValidation();
  bool _saving = false;
  bool _refreshingSettings = false;
  bool _refreshingInterfaces = false;
  bool _obscureAuthKey = true;
  bool _obscureProxyPassword = true;
  bool _authKeySet = false;
  bool _proxyPasswordSet = false;
  _Feedback? _feedback;
  String? _listenError;
  String? _controlUrlError;
  String? _hostnameError;
  String? _exitNodeError;
  final Set<String> _busyActions = {};

  @override
  void initState() {
    super.initState();
    final state = ref.read(tailnetControllerProvider);
    final config =
        state.status?.config ?? state.settings?.config ?? const Config();
    final secrets =
        state.status?.secrets ??
        state.settings?.secrets ??
        const SecretPresence();
    _snapshot = config;
    _snapshotSecrets = secrets;
    _authKeySet = secrets.authKeySet || config.authKey.isNotEmpty;
    _proxyPasswordSet =
        secrets.proxyPasswordSet || config.proxyAuth.password.isNotEmpty;
    _interfaceName = config.interfaceName.trim();
    _listenAddr = TextEditingController(text: config.listenAddr);
    _hostname = TextEditingController(text: config.hostname);
    _authKey = TextEditingController(text: config.authKey);
    _controlUrl = TextEditingController(text: config.controlUrl);
    _exitNode = TextEditingController(text: config.exitNode);
    _proxyUsername = TextEditingController(text: config.proxyAuth.username);
    _proxyPassword = TextEditingController(text: config.proxyAuth.password);
    _proxyPasswordFile = TextEditingController(
      text: config.proxyAuth.passwordFile,
    );
    _acceptRoutes = config.acceptRoutes;
    _allowPublic = config.allowPublic;
    _ephemeral = config.ephemeral;
    _exitNodeAllowLanAccess = config.exitNodeAllowLanAccess;
    _proxyAuthEnabled = config.proxyAuth.enabled || _proxyPasswordSet;
    _forwards = _makeForwardDrafts(config.forwards);
    _forwardListenErrors = List<String?>.filled(_forwards.length, null);
    _forwardTargetErrors = List<String?>.filled(_forwards.length, null);
  }

  @override
  void dispose() {
    _listenAddr.dispose();
    _hostname.dispose();
    _authKey.dispose();
    _controlUrl.dispose();
    _exitNode.dispose();
    _proxyUsername.dispose();
    _proxyPassword.dispose();
    _proxyPasswordFile.dispose();
    for (final draft in _forwards) {
      draft.dispose();
    }
    super.dispose();
  }

  static List<_ForwardDraft> _makeForwardDrafts(List<ForwardRule> rules) {
    return [
      for (final rule in rules)
        _ForwardDraft(listen: rule.listen, target: rule.target),
    ];
  }

  void _syncFromConfig(Config config, SecretPresence secrets) {
    final oldForwards = _forwards;
    _snapshot = config;
    _snapshotSecrets = secrets;
    _authKeySet = secrets.authKeySet || config.authKey.isNotEmpty;
    _proxyPasswordSet =
        secrets.proxyPasswordSet || config.proxyAuth.password.isNotEmpty;
    _interfaceName = config.interfaceName.trim();
    _listenAddr.text = config.listenAddr;
    _hostname.text = config.hostname;
    _authKey.text = config.authKey;
    _controlUrl.text = config.controlUrl;
    _exitNode.text = config.exitNode;
    _proxyUsername.text = config.proxyAuth.username;
    _proxyPassword.text = config.proxyAuth.password;
    _proxyPasswordFile.text = config.proxyAuth.passwordFile;
    _acceptRoutes = config.acceptRoutes;
    _allowPublic = config.allowPublic;
    _ephemeral = config.ephemeral;
    _exitNodeAllowLanAccess = config.exitNodeAllowLanAccess;
    _proxyAuthEnabled = config.proxyAuth.enabled || _proxyPasswordSet;
    _forwards = _makeForwardDrafts(config.forwards);
    _forwardListenErrors = List<String?>.filled(_forwards.length, null);
    _forwardTargetErrors = List<String?>.filled(_forwards.length, null);
    _proxyAuthValidation = const ProxyAuthValidation();
    _listenError = null;
    _controlUrlError = null;
    _hostnameError = null;
    _exitNodeError = null;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      for (final draft in oldForwards) {
        draft.dispose();
      }
    });
  }

  List<ForwardRule> get _draftForwards {
    return [
      for (final draft in _forwards)
        ForwardRule(
          listen: draft.listen.text.trim(),
          target: draft.target.text.trim(),
        ),
    ];
  }

  ProxyAuthConfig get _draftProxyAuth {
    if (!_proxyAuthEnabled) {
      return const ProxyAuthConfig();
    }
    return ProxyAuthConfig(
      username: _proxyUsername.text.trim(),
      password: _proxyPassword.text,
      passwordFile: _proxyPasswordFile.text.trim(),
    );
  }

  Map<String, Object?> _buildPatch() {
    final patch = <String, Object?>{};
    final interfaceName = _interfaceName.trim();
    final listenAddr = _listenAddr.text.trim();
    final hostname = _hostname.text.trim();
    final authKey = _authKey.text.trim();
    final controlUrl = _controlUrl.text.trim();
    final exitNode = _exitNode.text.trim();
    if (interfaceName != _snapshot.interfaceName.trim()) {
      patch['interfaceName'] = interfaceName;
    }
    if (listenAddr != _snapshot.listenAddr.trim()) {
      patch['listenAddr'] = listenAddr;
    }
    if (hostname != _snapshot.hostname.trim()) {
      patch['hostname'] = hostname;
    }
    if (!(_authKeySet && authKey.isEmpty) &&
        authKey != _snapshot.authKey.trim()) {
      patch['authKey'] = authKey;
    }
    if (controlUrl != _snapshot.controlUrl.trim()) {
      patch['controlUrl'] = controlUrl;
    }
    if (exitNode != _snapshot.exitNode.trim()) {
      patch['exitNode'] = exitNode;
    }
    if (_acceptRoutes != _snapshot.acceptRoutes) {
      patch['acceptRoutes'] = _acceptRoutes;
    }
    if (_allowPublic != _snapshot.allowPublic) {
      patch['allowPublic'] = _allowPublic;
    }
    if (_ephemeral != _snapshot.ephemeral) {
      patch['ephemeral'] = _ephemeral;
    }
    if (_exitNodeAllowLanAccess != _snapshot.exitNodeAllowLanAccess) {
      patch['exitNodeAllowLanAccess'] = _exitNodeAllowLanAccess;
    }
    final forwards = _draftForwards;
    if (!listEquals(forwards, _snapshot.forwards)) {
      patch['forwards'] = [for (final rule in forwards) rule.toJson()];
    }
    final proxyAuth = _draftProxyAuth;
    if (proxyAuth != _snapshot.proxyAuth) {
      patch['proxyAuth'] = proxyAuth.toJson();
    }
    return patch;
  }

  void _resetDraft() {
    if (_saving) {
      return;
    }
    setState(() {
      _syncFromConfig(_snapshot, _snapshotSecrets);
      _feedback = null;
    });
  }

  Future<void> _confirmResetSecurity() async {
    if (_saving) {
      return;
    }
    final confirmed = await showFloatingDialog<bool>(
      context: context,
      child: const _SecurityResetDialog(),
    );
    if (confirmed != true || !mounted) {
      return;
    }
    setState(() {
      _saving = true;
      _feedback = null;
    });
    try {
      await ref.read(tailnetControllerProvider.notifier).resetSecurity();
      if (!mounted) {
        return;
      }
      final state = ref.read(tailnetControllerProvider);
      final config =
          state.status?.config ?? state.settings?.config ?? const Config();
      final secrets =
          state.status?.secrets ??
          state.settings?.secrets ??
          const SecretPresence();
      setState(() {
        _syncFromConfig(config, secrets);
        _feedback = const _Feedback.success('安全数据已重置，请重新选择网卡并填写 Tailnet 凭据');
      });
    } catch (error) {
      if (mounted) {
        setState(
          () => _feedback = _Feedback.error('重置失败：${errorTextOf(error)}'),
        );
      }
    } finally {
      if (mounted) {
        setState(() => _saving = false);
      }
    }
  }

  bool _validateForwards() {
    final listenErrors = List<String?>.filled(_forwards.length, null);
    final targetErrors = List<String?>.filled(_forwards.length, null);
    var valid = true;
    final listenAddr = _listenAddr.text.trim();
    for (var index = 0; index < _forwards.length; index++) {
      final draft = _forwards[index];
      final others = <String>[
        for (var other = 0; other < _forwards.length; other++)
          if (other != index && _forwards[other].listen.text.trim().isNotEmpty)
            _forwards[other].listen.text.trim(),
      ];
      final listenError = validateForwardListen(
        draft.listen.text,
        listenAddr: listenAddr,
        otherListens: others,
      );
      final targetError = validateForwardTarget(draft.target.text);
      listenErrors[index] = listenError;
      targetErrors[index] = targetError;
      if (listenError != null || targetError != null) {
        valid = false;
      }
    }
    final countError = validateForwardCount(_forwards.length);
    if (countError != null) {
      valid = false;
    }
    setState(() {
      _forwardListenErrors = listenErrors;
      _forwardTargetErrors = targetErrors;
    });
    return valid;
  }

  bool _validateProxyAuth() {
    final validation = validateProxyAuthForm(
      enabled: _proxyAuthEnabled,
      username: _proxyUsername.text,
      password: _proxyPassword.text,
      passwordFile: _proxyPasswordFile.text,
      passwordSet: _proxyPasswordSet,
    );
    setState(() => _proxyAuthValidation = validation);
    return validation.isValid;
  }

  Future<void> _save() async {
    if (_saving) {
      return;
    }
    final listenError = validateListenAddr(_listenAddr.text);
    final controlUrlError = validateControlUrl(_controlUrl.text);
    final hostnameError = validateHostname(_hostname.text);
    final exitNodeError = validateExitNode(_exitNode.text);
    setState(() {
      _listenError = listenError;
      _controlUrlError = controlUrlError;
      _hostnameError = hostnameError;
      _exitNodeError = exitNodeError;
    });
    final forwardsValid = _validateForwards();
    final proxyAuthValid = _validateProxyAuth();
    if (listenError != null ||
        controlUrlError != null ||
        hostnameError != null ||
        exitNodeError != null ||
        !forwardsValid ||
        !proxyAuthValid) {
      setState(
        () =>
            _feedback = const _Feedback.error('请先修正表单中的错误', nearActions: true),
      );
      return;
    }
    final patch = _buildPatch();
    if (patch.isEmpty) {
      setState(
        () => _feedback = const _Feedback.info('没有需要保存的更改', nearActions: true),
      );
      return;
    }
    try {
      final controller = ref.read(tailnetControllerProvider.notifier);
      if (!await ensureAdminUnlocked(context, ref)) {
        if (mounted) {
          setState(
            () =>
                _feedback = const _Feedback.info('已取消管理员验证', nearActions: true),
          );
        }
        return;
      }
      if (!mounted) {
        return;
      }
      setState(() {
        _saving = true;
        _feedback = null;
      });
      try {
        await controller.saveSettings(patch);
      } on ApiException catch (error) {
        if (error.statusCode != 403 || !mounted) {
          rethrow;
        }
        setState(() => _saving = false);
        if (!await ensureAdminUnlocked(context, ref)) {
          if (mounted) {
            setState(
              () => _feedback = const _Feedback.info(
                '已取消管理员验证',
                nearActions: true,
              ),
            );
          }
          return;
        }
        if (!mounted) {
          return;
        }
        setState(() => _saving = true);
        await controller.saveSettings(patch);
      }
      if (!mounted) {
        return;
      }
      final state = ref.read(tailnetControllerProvider);
      final saved = state.status?.config ?? state.settings?.config ?? _snapshot;
      final secrets =
          state.status?.secrets ??
          state.settings?.secrets ??
          const SecretPresence();
      setState(() {
        _syncFromConfig(saved, secrets);
        _feedback = const _Feedback.success('设置已保存', nearActions: true);
      });
    } catch (error) {
      if (!mounted) {
        return;
      }
      setState(
        () => _feedback = _Feedback.error(
          '保存失败：${errorTextOf(error)}',
          nearActions: true,
        ),
      );
    } finally {
      if (mounted && _saving) {
        setState(() => _saving = false);
      }
    }
  }

  Future<void> _refreshSettings() async {
    if (_saving ||
        _refreshingSettings ||
        _refreshingInterfaces ||
        _busyActions.isNotEmpty) {
      return;
    }
    setState(() {
      _refreshingSettings = true;
      _feedback = null;
    });
    try {
      await ref.read(tailnetControllerProvider.notifier).refreshSettings();
      if (!mounted) {
        return;
      }
      final latest = ref.read(tailnetControllerProvider).settings;
      if (latest != null) {
        setState(() {
          _syncFromConfig(latest.config, latest.secrets);
          _feedback = const _Feedback.success('已重新加载设置');
        });
      }
    } catch (error) {
      if (mounted) {
        setState(
          () => _feedback = _Feedback.error('重新加载失败：${errorTextOf(error)}'),
        );
      }
    } finally {
      if (mounted) {
        setState(() => _refreshingSettings = false);
      }
    }
  }

  Future<void> _refreshInterfaces() async {
    if (_saving || _refreshingInterfaces) {
      return;
    }
    setState(() {
      _refreshingInterfaces = true;
      _feedback = null;
    });
    try {
      await ref.read(tailnetControllerProvider.notifier).refreshInterfaces();
      if (mounted) {
        setState(() => _feedback = const _Feedback.success('网卡列表已刷新'));
      }
    } catch (error) {
      if (mounted) {
        setState(
          () => _feedback = _Feedback.error('刷新网卡失败：${errorTextOf(error)}'),
        );
      }
    } finally {
      if (mounted) {
        setState(() => _refreshingInterfaces = false);
      }
    }
  }

  Future<void> _pickInterface() async {
    if (_saving) {
      return;
    }
    final state = ref.read(tailnetControllerProvider);
    final interfaces = state.interfaces;
    final options = <PickerOption>[
      for (final info in interfaces)
        PickerOption(
          value: info.name,
          title: info.name,
          subtitle: info.addresses.isEmpty ? null : info.addresses.join(', '),
          trailingLabel: info.isDefault
              ? '默认'
              : (info.loopback ? '回环' : (info.up ? null : '未启用')),
          enabled: info.selectable || info.name == _interfaceName,
          key: Key('interface-option-${info.name}'),
          radioKey: Key('interface-radio-${info.name}'),
        ),
      const PickerOption(
        value: '',
        title: '不绑定网卡',
        subtitle: '不允许任何网卡（全部按黑名单 fail-closed，仅控制 API）',
        key: Key('interface-option-none'),
        radioKey: Key('interface-radio-none'),
      ),
    ];
    final selected = await showOptionPickerDialog(
      context: context,
      title: '选择网卡',
      subtitle: '单选允许出口：只有选中的网卡允许承载流量，未选中的网卡一律按黑名单处理；所选网卡不可用时 fail-closed。',
      selectedValue: _interfaceName,
      options: options,
      selectionIndicator: OptionSelectionIndicator.radio,
    );
    if (selected == null || !mounted) {
      return;
    }
    setState(() {
      _interfaceName = selected;
      _feedback = selected.isEmpty
          ? const _Feedback.info('已选择不绑定网卡，全部网卡按黑名单 fail-closed')
          : _Feedback.info('已选择允许网卡 $selected，保存后生效');
    });
  }

  Future<void> _pickExitNode() async {
    if (_saving) {
      return;
    }
    final peers = ref.read(tailnetControllerProvider).status?.peers ?? const [];
    final options = <PickerOption>[
      const PickerOption(
        value: '',
        title: '不使用出口节点',
        subtitle: '公网流量不经过其他设备',
        key: Key('exit-option-none'),
      ),
      for (final peer in peers)
        if (peer.exitNodeOption)
          if (_peerSelectorValue(peer).isNotEmpty)
            PickerOption(
              value: _peerSelectorValue(peer),
              title: _peerSelectorValue(peer),
              subtitle: _exitNodeOptionSubtitle(peer),
              trailingLabel: peer.online ? '在线' : '离线',
              key: Key('exit-option-${_peerSelectorValue(peer)}'),
              selectedKey: Key(
                'exit-option-selected-${_peerSelectorValue(peer)}',
              ),
            ),
    ];
    final selected = await showOptionPickerDialog(
      context: context,
      title: '选择出口节点',
      subtitle: '仅列出允许作为出口节点的设备；也可手动填写设备名、IP 或 auto:<expr>。',
      selectedValue: _exitNode.text.trim(),
      options: options,
    );
    if (selected == null || !mounted) {
      return;
    }
    setState(() {
      _exitNode.text = selected;
      _exitNodeError = null;
      _feedback = null;
    });
  }

  static String _peerSelectorValue(Peer peer) {
    final hostname = peer.hostname.trim();
    if (hostname.isNotEmpty) {
      return hostname;
    }
    return peer.primaryAddress ?? peer.id.trim();
  }

  static String _exitNodeOptionSubtitle(Peer peer) {
    final parts = <String>[
      if (!peer.online) '离线',
      if (peer.addresses.isNotEmpty) peer.addresses.join(', '),
    ];
    return parts.isEmpty ? '允许作为出口节点' : parts.join(' · ');
  }

  InterfaceInfo? _findDefaultInterface(List<InterfaceInfo> interfaces) {
    for (final info in interfaces) {
      if (info.isDefault && info.selectable) {
        return info;
      }
    }
    return null;
  }

  void _useDefaultInterface() {
    if (_saving) {
      return;
    }
    final interfaces = ref.read(tailnetControllerProvider).interfaces;
    final defaultInfo = _findDefaultInterface(interfaces);
    if (defaultInfo == null) {
      setState(() => _feedback = const _Feedback.error('未找到当前默认网卡，请先刷新网卡列表'));
      return;
    }
    setState(() {
      _interfaceName = defaultInfo.name;
      _feedback = _Feedback.info('已选择默认网卡 ${defaultInfo.name}，保存后生效');
    });
  }

  void _addForward() {
    if (_saving) {
      return;
    }
    if (_forwards.length >= maxForwardRules) {
      setState(
        () => _feedback = _Feedback.error('最多配置 $maxForwardRules 条端口转发'),
      );
      return;
    }
    setState(() {
      _forwards.add(_ForwardDraft());
      _forwardListenErrors = [..._forwardListenErrors, null];
      _forwardTargetErrors = [..._forwardTargetErrors, null];
      _feedback = null;
    });
  }

  void _removeForward(int index) {
    if (_saving || index < 0 || index >= _forwards.length) {
      return;
    }
    final removed = _forwards[index];
    setState(() {
      _forwards.removeAt(index);
      _forwardListenErrors = [..._forwardListenErrors]..removeAt(index);
      _forwardTargetErrors = [..._forwardTargetErrors]..removeAt(index);
      _feedback = null;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) => removed.dispose());
  }

  Future<void> _runPreferenceAction(
    String key,
    Future<void> Function() action,
    String successMessage,
  ) async {
    if (_busyActions.contains(key) || _saving) {
      return;
    }
    setState(() {
      _busyActions.add(key);
      _feedback = null;
    });
    try {
      await action();
      if (mounted) {
        setState(() => _feedback = _Feedback.success(successMessage));
      }
    } catch (error) {
      if (mounted) {
        setState(() => _feedback = _Feedback.error(errorTextOf(error)));
      }
    } finally {
      if (mounted) {
        setState(() => _busyActions.remove(key));
      }
    }
  }

  Future<void> _toggleLaunchAtLogin(bool value) {
    return _runPreferenceAction(
      'launch-at-login',
      () => ref.read(preferencesProvider.notifier).setLaunchAtLogin(value),
      value ? '已开启开机自启' : '已关闭开机自启',
    );
  }

  Future<void> _toggleStartMinimized(bool value) {
    return _runPreferenceAction(
      'start-minimized',
      () => ref.read(preferencesProvider.notifier).setStartMinimized(value),
      value ? '已开启启动最小化到托盘（下次启动生效）' : '已关闭启动最小化到托盘',
    );
  }

  Future<void> _openDirectory(String key, String path, String label) async {
    if (path.trim().isEmpty) {
      setState(() => _feedback = _Feedback.error('$label路径为空'));
      return;
    }
    await _runPreferenceAction(
      key,
      () => ref.read(directoryOpenerProvider)(path),
      '已打开$label',
    );
  }

  ForwardStatus? _forwardStatusFor(int index, List<ForwardRule> draftRules) {
    final status = ref.read(tailnetControllerProvider).status;
    if (status == null ||
        index < 0 ||
        index >= draftRules.length ||
        index >= status.forwards.length) {
      return null;
    }
    final item = status.forwards[index];
    final rule = draftRules[index];
    if (item.listen == rule.listen && item.target == rule.target) {
      return item;
    }
    return null;
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(tailnetControllerProvider);
    final preferences = ref.watch(preferencesProvider);
    final status = state.status;
    final settings = state.settings;
    final scheme = context.colorScheme;
    final dataDir = settings?.dataDir ?? status?.dataDir ?? '';
    final configPath = settings?.configPath ?? status?.configPath ?? '';
    final configuredStateDir =
        settings?.config.stateDir.trim() ??
        status?.config.stateDir.trim() ??
        '';
    final effectiveStateDir = configuredStateDir.isNotEmpty
        ? configuredStateDir
        : (dataDir.isEmpty ? '—' : p.join(dataDir, 'state'));
    final configDir = configPath.trim().isNotEmpty
        ? p.dirname(configPath)
        : dataDir;
    InterfaceInfo? selectedInterface;
    for (final info in state.interfaces) {
      if (info.name == _interfaceName) {
        selectedInterface = info;
        break;
      }
    }
    final defaultInterface = _findDefaultInterface(state.interfaces);
    final interfaceSummary = _interfaceName.isEmpty
        ? '未选择允许网卡（全部黑名单，仅控制 API）'
        : selectedInterface == null || selectedInterface.addresses.isEmpty
        ? _interfaceName
        : '$_interfaceName · ${selectedInterface.addresses.join(', ')}';
    final onlinePeers = (status?.peers ?? const <Peer>[])
        .where((peer) => peer.online && peer.hostname.trim().isNotEmpty)
        .toList(growable: false);
    final draftRules = _draftForwards;
    final launchingBusy = _busyActions.contains('launch-at-login');
    final minimizedBusy = _busyActions.contains('start-minimized');
    final logsBusy = _busyActions.contains('open-logs');
    final configBusy = _busyActions.contains('open-config');

    return SingleChildScrollView(
      key: const Key('settings-page'),
      padding: pagePadding,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PageHeader(
            title: '设置',
            subtitle: '网卡绑定、节点、端口转发与桌面体验',
            trailing: _refreshingSettings
                ? Padding(
                    padding: const EdgeInsets.all(7),
                    child: ActivityIndicator(size: 18, color: scheme.primary),
                  )
                : ActionIconButton(
                    key: const Key('settings-refresh'),
                    glyph: AppGlyphs.refresh,
                    tooltip: '重新加载设置',
                    onPressed: () => unawaited(_refreshSettings()),
                  ),
          ),
          if (_interfaceName.trim().isEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: NoticeBanner(
                key: const Key('settings-interface-warning'),
                level: NoticeLevel.warning,
                title: '尚未选择允许网卡',
                message:
                    '未选择允许网卡，所有网卡均按黑名单 fail-closed；tailnet 将以未配置状态运行，无法建立代理连接。',
              ),
            ),
          if (_feedback != null && !_feedback!.nearActions)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: NoticeBanner(
                key: const Key('settings-feedback'),
                level: _feedback!.level,
                message: _feedback!.message,
              ),
            ),
          _section(
            context,
            title: '网络',
            rows: [
              _FormRow(
                leading: GlyphIcon(AppGlyphs.wifi, color: scheme.primary),
                title: const Text('网卡'),
                subtitle: Text(
                  interfaceSummary,
                  key: const Key('settings-interface-value'),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                trailing: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (_refreshingInterfaces)
                      Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 6),
                        child: ActivityIndicator(
                          size: 16,
                          color: scheme.primary,
                        ),
                      )
                    else
                      ActionIconButton(
                        key: const Key('interface-refresh'),
                        glyph: AppGlyphs.refresh,
                        tooltip: '刷新网卡列表',
                        onPressed: _refreshInterfaces,
                      ),
                    const SizedBox(width: 6),
                    TextButton(
                      key: const Key('interface-selector'),
                      onPressed: _pickInterface,
                      child: Text(_interfaceName.isEmpty ? '选择' : '更改'),
                    ),
                  ],
                ),
                child: Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    Builder(
                      builder: (context) {
                        final canUseDefault =
                            defaultInterface != null && !_saving;
                        return IgnorePointer(
                          ignoring: !canUseDefault,
                          child: Opacity(
                            opacity: canUseDefault ? 1 : 0.5,
                            child: OutlinedButton.icon(
                              key: const Key('interface-use-default'),
                              onPressed: _useDefaultInterface,
                              icon: GlyphIcon(
                                AppGlyphs.check,
                                size: 16,
                                color: scheme.primary,
                              ),
                              label: const Text('使用当前默认网卡'),
                            ),
                          ),
                        );
                      },
                    ),
                  ],
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.link,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('监听地址'),
                subtitle: const Text('本地 HTTP/CONNECT/SOCKS5 代理地址，仅支持回环地址'),
                child: TextField(
                  key: const Key('listen-addr-field'),
                  controller: _listenAddr,
                  enabled: !_saving,
                  decoration: InputDecoration(
                    hintText: '127.0.0.1:7891',
                    helperText: '例如 127.0.0.1:7891、localhost:7891 或 [::1]:7891',
                    errorText: _listenError,
                  ),
                  onChanged: (_) {
                    if (_listenError != null) {
                      setState(() => _listenError = null);
                    }
                  },
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('允许公网直连'),
                subtitle: const Text(
                  '关闭时只允许 tailnet/子网/exit-node 路由，公网直连需显式开启',
                ),
                trailing: Switch(
                  key: const Key('allow-public-switch'),
                  value: _allowPublic,
                  onChanged: _saving
                      ? null
                      : (value) => setState(() => _allowPublic = value),
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('接受子网路由'),
                subtitle: const Text('接受 tailnet 中广播的子网路由'),
                trailing: Switch(
                  key: const Key('accept-routes-switch'),
                  value: _acceptRoutes,
                  onChanged: _saving
                      ? null
                      : (value) => setState(() => _acceptRoutes = value),
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('出口节点'),
                subtitle: const Text(
                  '仅列出允许作为出口节点的设备；可手动填写设备名、IP 或 auto:<expr>',
                ),
                trailing: TextButton(
                  key: const Key('exit-node-picker'),
                  onPressed: _pickExitNode,
                  child: const Text('选择'),
                ),
                child: TextField(
                  key: const Key('exit-node-field'),
                  controller: _exitNode,
                  enabled: !_saving,
                  decoration: InputDecoration(
                    hintText: '留空不使用，或手动输入 auto:any',
                    errorText: _exitNodeError,
                  ),
                  onChanged: (_) {
                    if (_exitNodeError != null) {
                      setState(() => _exitNodeError = null);
                    }
                  },
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.devices,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('允许访问局域网'),
                subtitle: const Text('通过出口节点访问其所在局域网'),
                trailing: Switch(
                  key: const Key('exit-node-allow-lan-switch'),
                  value: _exitNodeAllowLanAccess,
                  onChanged: _saving
                      ? null
                      : (value) =>
                            setState(() => _exitNodeAllowLanAccess = value),
                ),
              ),
            ],
            footer: '单选允许出口：仅选中的网卡允许承载 Tailscale 控制面与节点流量，其余网卡一律按黑名单 fail-closed；不创建系统 TUN 网卡。',
          ),
          _section(
            context,
            title: 'TCP 端口转发',
            rows: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            '${_forwards.length}/$maxForwardRules 条规则',
                            key: const Key('forward-count'),
                            style: AppTextStyle.footnote
                                .of(context, emphasized: true)
                                .copyWith(color: scheme.onSurfaceVariant),
                          ),
                        ),
                        Builder(
                          builder: (context) {
                            final canAdd =
                                !_saving && _forwards.length < maxForwardRules;
                            return IgnorePointer(
                              ignoring: !canAdd,
                              child: Opacity(
                                opacity: canAdd ? 1 : 0.5,
                                child: OutlinedButton.icon(
                                  key: const Key('forward-add'),
                                  onPressed: _addForward,
                                  icon: GlyphIcon(
                                    AppGlyphs.check,
                                    size: 16,
                                    color: scheme.primary,
                                  ),
                                  label: const Text('添加转发'),
                                ),
                              ),
                            );
                          },
                        ),
                      ],
                    ),
                    const SizedBox(height: 8),
                    ConstrainedBox(
                      constraints: const BoxConstraints(maxHeight: 340),
                      child: SingleChildScrollView(
                        key: const Key('forward-list-scroll'),
                        child: _forwards.isEmpty
                            ? Padding(
                                padding: const EdgeInsets.symmetric(
                                  vertical: 18,
                                ),
                                child: Text(
                                  '尚未配置端口转发。添加规则后，保存设置立即生效。',
                                  key: const Key('forward-empty'),
                                  style: AppTextStyle.footnote
                                      .of(context)
                                      .copyWith(color: scheme.onSurfaceVariant),
                                ),
                              )
                            : Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  for (
                                    var index = 0;
                                    index < _forwards.length;
                                    index++
                                  )
                                    _buildForwardRow(
                                      context,
                                      index,
                                      draftRules,
                                    ),
                                ],
                              ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
            footer: '监听地址必须是回环地址且不能重复；目标按 host:port 填写（如 db.tailnet:5432），不包含协议、路径或用户信息。',
          ),
          _section(
            context,
            title: '代理认证',
            rows: [
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.lockOpen,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('启用代理认证'),
                subtitle: const Text('主代理同时支持 HTTP Basic 与 SOCKS5 RFC 1929 认证'),
                trailing: Switch(
                  key: const Key('proxy-auth-switch'),
                  value: _proxyAuthEnabled,
                  onChanged: _saving
                      ? null
                      : (value) => setState(() {
                          _proxyAuthEnabled = value;
                          _proxyAuthValidation = const ProxyAuthValidation();
                        }),
                ),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
                child: NoticeBanner(
                  key: const Key('proxy-auth-hint'),
                  level: NoticeLevel.info,
                  glyph: AppGlyphs.info,
                  message: '代理仅监听回环地址；启用认证可防止本机其他用户或进程未经授权使用端口。凭据仅加密保存在本机 config.json，不会写入日志。',
                ),
              ),
              if (_proxyAuthEnabled) ...[
                _FormRow(
                  leading: GlyphIcon(
                    AppGlyphs.account,
                    color: scheme.onSurfaceVariant,
                  ),
                  title: const Text('用户名'),
                  subtitle: const Text('启用认证时必填，最多 255 字节'),
                  child: TextField(
                    key: const Key('proxy-auth-username'),
                    controller: _proxyUsername,
                    enabled: !_saving,
                    decoration: InputDecoration(
                      hintText: '例如 tailnet',
                      errorText: _proxyAuthValidation.usernameError,
                    ),
                    onChanged: (_) {
                      if (_proxyAuthValidation.usernameError != null) {
                        setState(() {
                          _proxyAuthValidation = ProxyAuthValidation(
                            passwordError: _proxyAuthValidation.passwordError,
                            passwordFileError:
                                _proxyAuthValidation.passwordFileError,
                            generalError: _proxyAuthValidation.generalError,
                          );
                        });
                      }
                    },
                  ),
                ),
                _FormRow(
                  leading: GlyphIcon(
                    AppGlyphs.key,
                    color: scheme.onSurfaceVariant,
                  ),
                  title: const Text('密码'),
                  subtitle: const Text('与密码文件二选一，最多 255 字节'),
                  child: TextField(
                    key: const Key('proxy-auth-password'),
                    controller: _proxyPassword,
                    enabled: !_saving,
                    obscureText: _obscureProxyPassword,
                    decoration: InputDecoration(
                      hintText: _proxyPasswordSet ? '已保存，留空保持不变' : '代理密码',
                      errorText: _proxyAuthValidation.passwordError,
                      suffix: Padding(
                        padding: const EdgeInsets.only(right: 4),
                        child: ActionIconButton(
                          key: const Key('proxy-auth-visible'),
                          glyph: _obscureProxyPassword
                              ? AppGlyphs.eye
                              : AppGlyphs.eyeOff,
                          tooltip: _obscureProxyPassword ? '显示密码' : '隐藏密码',
                          filled: false,
                          onPressed: () => setState(
                            () =>
                                _obscureProxyPassword = !_obscureProxyPassword,
                          ),
                        ),
                      ),
                    ),
                    onChanged: (_) {
                      if (_proxyAuthValidation.passwordError != null ||
                          _proxyAuthValidation.generalError != null) {
                        setState(() {
                          _proxyAuthValidation = ProxyAuthValidation(
                            usernameError: _proxyAuthValidation.usernameError,
                            passwordFileError:
                                _proxyAuthValidation.passwordFileError,
                          );
                        });
                      }
                    },
                  ),
                ),
                _FormRow(
                  leading: GlyphIcon(
                    AppGlyphs.dns,
                    color: scheme.onSurfaceVariant,
                  ),
                  title: const Text('密码文件'),
                  subtitle: const Text(
                    '可选。绝对路径，或相对于 config.json 所在目录；文件最多 4096 字节',
                  ),
                  child: TextField(
                    key: const Key('proxy-auth-password-file'),
                    controller: _proxyPasswordFile,
                    enabled: !_saving,
                    decoration: InputDecoration(
                      hintText: r'例如 C:\tailnet\proxy-password.txt',
                      errorText: _proxyAuthValidation.passwordFileError,
                    ),
                    onChanged: (_) {
                      if (_proxyAuthValidation.passwordFileError != null ||
                          _proxyAuthValidation.generalError != null) {
                        setState(() {
                          _proxyAuthValidation = ProxyAuthValidation(
                            usernameError: _proxyAuthValidation.usernameError,
                            passwordError: _proxyAuthValidation.passwordError,
                          );
                        });
                      }
                    },
                  ),
                ),
                if (_proxyAuthValidation.generalError != null)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
                    child: NoticeBanner(
                      key: const Key('proxy-auth-error'),
                      level: NoticeLevel.error,
                      message: _proxyAuthValidation.generalError!,
                    ),
                  ),
              ],
            ],
            footer: '关闭代理认证时保存会清空用户名、密码与密码文件路径；凭据不会写入日志。',
          ),
          _section(
            context,
            title: '节点',
            rows: [
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.devices,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('主机名'),
                subtitle: const Text('留空时使用系统主机名'),
                child: TextField(
                  key: const Key('hostname-field'),
                  controller: _hostname,
                  enabled: !_saving,
                  decoration: InputDecoration(
                    hintText: '例如 tailnet-pc',
                    errorText: _hostnameError,
                  ),
                  onChanged: (_) {
                    if (_hostnameError != null) {
                      setState(() => _hostnameError = null);
                    }
                  },
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.key,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('授权密钥'),
                subtitle: const Text('可选。加密保存后用于自动登录，不会写入日志'),
                child: TextField(
                  key: const Key('auth-key-field'),
                  controller: _authKey,
                  enabled: !_saving,
                  obscureText: _obscureAuthKey,
                  decoration: InputDecoration(
                    hintText: _authKeySet ? '已保存，留空保持不变' : 'tskey-auth-…',
                    suffix: Padding(
                      padding: const EdgeInsets.only(right: 4),
                      child: ActionIconButton(
                        key: const Key('auth-key-visible'),
                        glyph: _obscureAuthKey
                            ? AppGlyphs.eye
                            : AppGlyphs.eyeOff,
                        tooltip: _obscureAuthKey ? '显示授权密钥' : '隐藏授权密钥',
                        filled: false,
                        onPressed: () =>
                            setState(() => _obscureAuthKey = !_obscureAuthKey),
                      ),
                    ),
                  ),
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.link,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('控制服务器'),
                subtitle: const Text('留空使用 Tailscale 官方控制面'),
                child: TextField(
                  key: const Key('control-url-field'),
                  controller: _controlUrl,
                  enabled: !_saving,
                  decoration: InputDecoration(
                    hintText: 'https://controlplane.tailscale.com',
                    errorText: _controlUrlError,
                  ),
                  onChanged: (_) {
                    if (_controlUrlError != null) {
                      setState(() => _controlUrlError = null);
                    }
                  },
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.clock,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('临时节点'),
                subtitle: const Text('节点离线后自动从 tailnet 中移除'),
                trailing: Switch(
                  key: const Key('ephemeral-switch'),
                  value: _ephemeral,
                  onChanged: _saving
                      ? null
                      : (value) => setState(() => _ephemeral = value),
                ),
              ),
            ],
            footer:
                '当前在线设备：${onlinePeers.isEmpty ? '无' : onlinePeers.map((peer) => peer.hostname.trim()).join('、')}',
          ),
          _section(
            context,
            title: '桌面体验',
            rows: [
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.clock,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('开机自启'),
                subtitle: const Text('登录 Windows 时自动启动 tailnet（写入 HKCU Run）'),
                trailing: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (launchingBusy)
                      Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 6),
                        child: ActivityIndicator(
                          size: 16,
                          color: scheme.primary,
                        ),
                      ),
                    Switch(
                      key: const Key('launch-at-login-switch'),
                      value: preferences.launchAtLogin,
                      onChanged: _saving || launchingBusy
                          ? null
                          : (value) => unawaited(_toggleLaunchAtLogin(value)),
                    ),
                  ],
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.wifi,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('启动最小化到托盘'),
                subtitle: const Text('启动后隐藏主窗口，仅在托盘中运行（下次启动生效）'),
                trailing: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (minimizedBusy)
                      Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 6),
                        child: ActivityIndicator(
                          size: 16,
                          color: scheme.primary,
                        ),
                      ),
                    Switch(
                      key: const Key('start-minimized-switch'),
                      value: preferences.startMinimized,
                      onChanged: _saving || minimizedBusy
                          ? null
                          : (value) => unawaited(_toggleStartMinimized(value)),
                    ),
                  ],
                ),
              ),
            ],
            footer: '窗口位置与大小会自动记录；恢复时会校验并限制在当前显示器的工作区内。',
          ),
          _section(
            context,
            title: '目录与日志',
            rows: [
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.dns,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('状态目录（只读）'),
                subtitle: Text(
                  effectiveStateDir,
                  key: const Key('settings-state-dir'),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                trailing: CopyButton(
                  text: effectiveStateDir == '—' ? '' : effectiveStateDir,
                  tooltip: '复制状态目录',
                  message: '已复制状态目录',
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.link,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('配置文件'),
                subtitle: Text(
                  configPath.isEmpty ? '—' : configPath,
                  key: const Key('settings-config-path'),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                trailing: CopyButton(
                  text: configPath,
                  tooltip: '复制配置文件路径',
                  message: '已复制配置文件路径',
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.status,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('数据目录'),
                subtitle: Text(
                  dataDir.isEmpty ? '—' : dataDir,
                  key: const Key('settings-data-dir'),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                trailing: CopyButton(
                  text: dataDir,
                  tooltip: '复制数据目录',
                  message: '已复制数据目录',
                ),
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.openExternal,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('打开目录'),
                subtitle: const Text('在文件资源管理器中打开日志目录或配置目录'),
                child: Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    Builder(
                      builder: (context) {
                        final logsEnabled =
                            dataDir.isNotEmpty && !logsBusy && !_saving;
                        final logsWidget = OutlinedButton.icon(
                          key: const Key('settings-open-logs'),
                          onPressed: () => unawaited(
                            _openDirectory('open-logs', dataDir, '日志目录'),
                          ),
                          icon: logsBusy
                              ? ActivityIndicator(
                                  size: 14,
                                  color: scheme.primary,
                                )
                              : GlyphIcon(
                                  AppGlyphs.openExternal,
                                  size: 16,
                                  color: scheme.primary,
                                ),
                          label: Text(logsBusy ? '打开中…' : '打开日志目录'),
                        );
                        final configEnabled =
                            configDir.isNotEmpty && !configBusy && !_saving;
                        final configWidget = OutlinedButton.icon(
                          key: const Key('settings-open-config'),
                          onPressed: () => unawaited(
                            _openDirectory('open-config', configDir, '配置目录'),
                          ),
                          icon: configBusy
                              ? ActivityIndicator(
                                  size: 14,
                                  color: scheme.primary,
                                )
                              : GlyphIcon(
                                  AppGlyphs.openExternal,
                                  size: 16,
                                  color: scheme.primary,
                                ),
                          label: Text(configBusy ? '打开中…' : '打开配置目录'),
                        );
                        return Wrap(
                          spacing: 8,
                          runSpacing: 8,
                          children: [
                            IgnorePointer(
                              ignoring: !logsEnabled,
                              child: Opacity(
                                opacity: logsEnabled ? 1 : 0.5,
                                child: logsWidget,
                              ),
                            ),
                            IgnorePointer(
                              ignoring: !configEnabled,
                              child: Opacity(
                                opacity: configEnabled ? 1 : 0.5,
                                child: configWidget,
                              ),
                            ),
                          ],
                        );
                      },
                    ),
                  ],
                ),
              ),
            ],
            footer: '数据目录默认位于 %APPDATA%\\tailnet，状态目录默认位于其下的 state 子目录。',
          ),
          _section(
            context,
            title: '安全',
            rows: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const NoticeBanner(
                      key: Key('security-encryption-hint'),
                      level: NoticeLevel.info,
                      glyph: AppGlyphs.lockOpen,
                      message: '配置、Tailscale 节点身份与管理密码校验数据均使用 AES-GCM 加密，主密钥由 Windows DPAPI 当前用户保护；修改敏感设置时需要管理员密码。',
                    ),
                    const SizedBox(height: 12),
                    Row(
                      children: [
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Text(
                                '重置安全数据',
                                style: AppTextStyle.body
                                    .of(context, emphasized: true)
                                    .copyWith(color: scheme.onSurface),
                              ),
                              const SizedBox(height: 2),
                              Text(
                                '忘记管理员密码时使用：清除加密配置、管理员密码和 Tailscale 节点状态，保留桌面偏好，然后重新填写 Tailnet 凭据。',
                                style: AppTextStyle.footnote
                                    .of(context)
                                    .copyWith(color: scheme.onSurfaceVariant),
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(width: 12),
                        OutlinedButton(
                          key: const Key('security-reset-button'),
                          onPressed: _saving
                              ? null
                              : () => unawaited(_confirmResetSecurity()),
                          child: const Text('重置'),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ],
            footer: '重置不会删除日志与界面偏好，但会清除已保存的 Tailnet 授权密钥和节点身份。',
          ),
          if (_feedback != null && _feedback!.nearActions)
            Padding(
              padding: const EdgeInsets.only(top: 16),
              child: NoticeBanner(
                key: const Key('settings-feedback'),
                level: _feedback!.level,
                message: _feedback!.message,
              ),
            ),
          Padding(
            padding: const EdgeInsets.only(top: 16),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                IgnorePointer(
                  ignoring: _saving,
                  child: Opacity(
                    opacity: _saving ? 0.5 : 1,
                    child: TextButton(
                      key: const Key('settings-reset'),
                      onPressed: _resetDraft,
                      child: const Text('撤销更改'),
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                FilledButton.icon(
                  key: const Key('settings-save'),
                  onPressed: _save,
                  style: ButtonStyle(
                    foregroundColor: WidgetStatePropertyAll(
                      scheme.onPrimary.withValues(alpha: _saving ? 0.6 : 1),
                    ),
                    backgroundColor: WidgetStateProperty.resolveWith((states) {
                      if (_saving) {
                        return scheme.primary.withValues(alpha: 0.5);
                      }
                      if (states.contains(WidgetState.disabled)) {
                        return scheme.onSurface.withValues(alpha: 0.12);
                      }
                      return scheme.primary;
                    }),
                  ),
                  icon: _saving
                      ? ActivityIndicator(size: 14, color: scheme.onPrimary)
                      : GlyphIcon(
                          AppGlyphs.check,
                          size: 16,
                          color: scheme.onPrimary,
                        ),
                  label: Text(_saving ? '保存中…' : '保存设置'),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildForwardRow(
    BuildContext context,
    int index,
    List<ForwardRule> draftRules,
  ) {
    final scheme = context.colorScheme;
    final draft = _forwards[index];
    final listenError = index < _forwardListenErrors.length
        ? _forwardListenErrors[index]
        : null;
    final targetError = index < _forwardTargetErrors.length
        ? _forwardTargetErrors[index]
        : null;
    final status = _forwardStatusFor(index, draftRules);
    return Container(
      key: Key('forward-row-$index'),
      padding: const EdgeInsets.symmetric(vertical: 6),
      decoration: BoxDecoration(
        border: Border(
          bottom: index == _forwards.length - 1
              ? BorderSide.none
              : Divider.createBorderSide(context),
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                flex: 5,
                child: TextField(
                  key: Key('forward-listen-$index'),
                  controller: draft.listen,
                  enabled: !_saving,
                  decoration: InputDecoration(
                    hintText: '127.0.0.1:5432',
                    errorText: listenError,
                  ),
                  onChanged: (_) {
                    if (listenError != null) {
                      setState(() {
                        _forwardListenErrors = [..._forwardListenErrors]
                          ..[index] = null;
                      });
                    }
                  },
                ),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(6, 14, 6, 0),
                child: Text(
                  '→',
                  style: AppTextStyle.subheadline
                      .of(context, emphasized: true)
                      .copyWith(color: scheme.onSurfaceVariant),
                ),
              ),
              Expanded(
                flex: 6,
                child: TextField(
                  key: Key('forward-target-$index'),
                  controller: draft.target,
                  enabled: !_saving,
                  decoration: InputDecoration(
                    hintText: 'db.tailnet:5432',
                    errorText: targetError,
                  ),
                  onChanged: (_) {
                    if (targetError != null) {
                      setState(() {
                        _forwardTargetErrors = [..._forwardTargetErrors]
                          ..[index] = null;
                      });
                    }
                  },
                ),
              ),
              const SizedBox(width: 2),
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: IgnorePointer(
                  ignoring: _saving,
                  child: Opacity(
                    opacity: _saving ? 0.5 : 1,
                    child: ActionIconButton(
                      key: Key('forward-delete-$index'),
                      glyph: AppGlyphs.close,
                      tooltip: '删除转发规则',
                      onPressed: () => _removeForward(index),
                    ),
                  ),
                ),
              ),
            ],
          ),
          if (status != null)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Align(
                alignment: Alignment.centerLeft,
                child: status.hasError
                    ? Text(
                        '错误：${status.error}',
                        key: Key('forward-error-$index'),
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: AppTextStyle.caption1
                            .of(context)
                            .copyWith(color: scheme.error),
                      )
                    : StatusBadge(
                        key: Key('forward-status-$index'),
                        label: status.listening ? '监听中' : '未监听',
                        color: status.listening
                            ? scheme.success
                            : scheme.onSurfaceVariant,
                      ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _section(
    BuildContext context, {
    required String title,
    required List<Widget> rows,
    String? footer,
  }) {
    final children = <Widget>[];
    for (var index = 0; index < rows.length; index++) {
      if (index > 0) {
        children.add(
          const Padding(
            padding: EdgeInsets.only(left: 16),
            child: Divider(height: 1, thickness: 1),
          ),
        );
      }
      children.add(rows[index]);
    }
    return generateSection(
      title: title,
      footer: footer,
      items: [
        Card(
          inert: true,
          padding: EdgeInsets.zero,
          radius: AppCorner.listGroup,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: children,
          ),
        ),
      ],
    );
  }
}

class _FormRow extends StatelessWidget {
  const _FormRow({
    required this.title,
    this.subtitle,
    this.leading,
    this.trailing,
    this.child,
  });

  final Widget title;
  final Widget? subtitle;
  final Widget? leading;
  final Widget? trailing;
  final Widget? child;

  @override
  Widget build(BuildContext context) {
    final leading = this.leading;
    final subtitle = this.subtitle;
    final trailing = this.trailing;
    final child = this.child;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              if (leading != null) ...[leading, const SizedBox(width: 12)],
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    DefaultTextStyle(
                      style: context.listTitleStyle,
                      child: title,
                    ),
                    if (subtitle != null)
                      Padding(
                        padding: const EdgeInsets.only(top: 2),
                        child: DefaultTextStyle(
                          style: context.listSubtitleStyle,
                          child: subtitle,
                        ),
                      ),
                  ],
                ),
              ),
              if (trailing != null) ...[const SizedBox(width: 12), trailing],
            ],
          ),
          if (child != null)
            Padding(padding: const EdgeInsets.only(top: 10), child: child),
        ],
      ),
    );
  }
}

class _SecurityResetDialog extends StatefulWidget {
  const _SecurityResetDialog();

  @override
  State<_SecurityResetDialog> createState() => _SecurityResetDialogState();
}

class _SecurityResetDialogState extends State<_SecurityResetDialog> {
  final TextEditingController _confirm = TextEditingController();
  String? _error;

  @override
  void dispose() {
    _confirm.dispose();
    super.dispose();
  }

  void _submit() {
    if (_confirm.text.trim() != 'RESET') {
      setState(() => _error = '请输入 RESET 以确认重置');
      return;
    }
    Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      key: const Key('security-reset-dialog'),
      title: '重置安全数据',
      destructive: true,
      hasFields: true,
      actions: [
        TextButton(
          key: const Key('security-reset-cancel'),
          onPressed: () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          key: const Key('security-reset-confirm'),
          onPressed: _submit,
          child: const Text('重置'),
        ),
      ],
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Text(
            '此操作会清除加密配置、管理员密码、Tailnet 授权密钥和节点状态，且无法撤销。请重新选择网卡并填写 Tailnet 凭据。',
          ),
          const SizedBox(height: 12),
          TextField(
            key: const Key('security-reset-confirm-field'),
            controller: _confirm,
            autofocus: true,
            decoration: const InputDecoration(hintText: '输入 RESET 确认'),
            onSubmitted: (_) => _submit(),
          ),
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!, key: const Key('security-reset-error')),
          ],
        ],
      ),
    );
  }
}
