import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path/path.dart' as p;
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

class _Feedback {
  const _Feedback(this.message, this.level);

  const _Feedback.success(this.message) : level = NoticeLevel.success;

  const _Feedback.error(this.message) : level = NoticeLevel.error;

  const _Feedback.info(this.message) : level = NoticeLevel.info;

  final String message;
  final NoticeLevel level;
}

class _PickerOption {
  const _PickerOption({
    required this.value,
    required this.title,
    this.subtitle,
    this.trailingLabel,
    this.enabled = true,
    this.key,
  });

  final String value;
  final String title;
  final String? subtitle;
  final String? trailingLabel;
  final bool enabled;
  final Key? key;
}

class SettingsPage extends ConsumerStatefulWidget {
  const SettingsPage({super.key});

  @override
  ConsumerState<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends ConsumerState<SettingsPage> {
  late Config _snapshot;
  late String _interfaceName;
  late TextEditingController _listenAddr;
  late TextEditingController _hostname;
  late TextEditingController _authKey;
  late TextEditingController _controlUrl;
  late TextEditingController _exitNode;
  late bool _acceptRoutes;
  late bool _allowPublic;
  late bool _ephemeral;
  late bool _exitNodeAllowLanAccess;
  bool _saving = false;
  bool _refreshingInterfaces = false;
  bool _obscureAuthKey = true;
  _Feedback? _feedback;
  String? _listenError;
  String? _controlUrlError;
  String? _hostnameError;
  String? _exitNodeError;

  @override
  void initState() {
    super.initState();
    final state = ref.read(tailnetControllerProvider);
    final config =
        state.status?.config ?? state.settings?.config ?? const Config();
    _snapshot = config;
    _interfaceName = config.interfaceName.trim();
    _listenAddr = TextEditingController(text: config.listenAddr);
    _hostname = TextEditingController(text: config.hostname);
    _authKey = TextEditingController(text: config.authKey);
    _controlUrl = TextEditingController(text: config.controlUrl);
    _exitNode = TextEditingController(text: config.exitNode);
    _acceptRoutes = config.acceptRoutes;
    _allowPublic = config.allowPublic;
    _ephemeral = config.ephemeral;
    _exitNodeAllowLanAccess = config.exitNodeAllowLanAccess;
  }

  @override
  void dispose() {
    _listenAddr.dispose();
    _hostname.dispose();
    _authKey.dispose();
    _controlUrl.dispose();
    _exitNode.dispose();
    super.dispose();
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
    if (authKey != _snapshot.authKey.trim()) {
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
    return patch;
  }

  void _resetDraft() {
    if (_saving) {
      return;
    }
    setState(() {
      _interfaceName = _snapshot.interfaceName.trim();
      _listenAddr.text = _snapshot.listenAddr;
      _hostname.text = _snapshot.hostname;
      _authKey.text = _snapshot.authKey;
      _controlUrl.text = _snapshot.controlUrl;
      _exitNode.text = _snapshot.exitNode;
      _acceptRoutes = _snapshot.acceptRoutes;
      _allowPublic = _snapshot.allowPublic;
      _ephemeral = _snapshot.ephemeral;
      _exitNodeAllowLanAccess = _snapshot.exitNodeAllowLanAccess;
      _listenError = null;
      _controlUrlError = null;
      _hostnameError = null;
      _exitNodeError = null;
      _feedback = null;
    });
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
    if (listenError != null ||
        controlUrlError != null ||
        hostnameError != null ||
        exitNodeError != null) {
      setState(() => _feedback = const _Feedback.error('请先修正表单中的错误'));
      return;
    }
    final patch = _buildPatch();
    if (patch.isEmpty) {
      setState(() => _feedback = const _Feedback.info('没有需要保存的更改'));
      return;
    }
    setState(() {
      _saving = true;
      _feedback = null;
    });
    try {
      await ref.read(tailnetControllerProvider.notifier).saveSettings(patch);
      if (!mounted) {
        return;
      }
      final state = ref.read(tailnetControllerProvider);
      final saved = state.status?.config ?? state.settings?.config ?? _snapshot;
      setState(() {
        _snapshot = saved;
        _interfaceName = saved.interfaceName.trim();
        _listenAddr.text = saved.listenAddr;
        _hostname.text = saved.hostname;
        _authKey.text = saved.authKey;
        _controlUrl.text = saved.controlUrl;
        _exitNode.text = saved.exitNode;
        _acceptRoutes = saved.acceptRoutes;
        _allowPublic = saved.allowPublic;
        _ephemeral = saved.ephemeral;
        _exitNodeAllowLanAccess = saved.exitNodeAllowLanAccess;
        _feedback = const _Feedback.success('设置已保存');
      });
    } catch (error) {
      if (!mounted) {
        return;
      }
      setState(() => _feedback = _Feedback.error('保存失败：${errorTextOf(error)}'));
    } finally {
      if (mounted) {
        setState(() => _saving = false);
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
    final options = <_PickerOption>[
      for (final info in interfaces)
        _PickerOption(
          value: info.name,
          title: info.name,
          subtitle: info.addresses.isEmpty ? null : info.addresses.join(', '),
          trailingLabel: info.loopback ? '回环' : (info.up ? null : '未启用'),
          enabled: info.selectable || info.name == _interfaceName,
          key: Key('interface-option-${info.name}'),
        ),
      const _PickerOption(
        value: '',
        title: '不绑定网卡',
        subtitle: '仅启动控制 API（未配置状态）',
        key: Key('interface-option-none'),
      ),
    ];
    final selected = await showFloatingDialog<String>(
      context: context,
      child: _OptionPickerDialog(
        title: '选择网卡',
        subtitle: '选择一个已启用且非回环的网络接口，tailnet 会通过它建立连接。',
        selectedValue: _interfaceName,
        options: options,
      ),
    );
    if (selected == null || !mounted) {
      return;
    }
    setState(() {
      _interfaceName = selected;
      _feedback = null;
    });
  }

  Future<void> _pickExitNode() async {
    if (_saving) {
      return;
    }
    final peers = ref.read(tailnetControllerProvider).status?.peers ?? const [];
    final options = <_PickerOption>[
      const _PickerOption(
        value: '',
        title: '不使用出口节点',
        subtitle: '公网流量不经过其他设备',
        key: Key('exit-option-none'),
      ),
      const _PickerOption(
        value: 'auto:any',
        title: 'auto:any',
        subtitle: '自动选择任意可用的出口节点',
        key: Key('exit-option-auto-any'),
      ),
      for (final peer in peers)
        if (peer.online && peer.hostname.trim().isNotEmpty)
          _PickerOption(
            value: peer.hostname.trim(),
            title: peer.hostname.trim(),
            subtitle: peer.addresses.join(', '),
            key: Key('exit-option-${peer.hostname.trim()}'),
          ),
    ];
    final selected = await showFloatingDialog<String>(
      context: context,
      child: _OptionPickerDialog(
        title: '选择出口节点',
        subtitle: '也可在文本框中手动填写设备名、IP 或 auto:any。',
        selectedValue: _exitNode.text.trim(),
        options: options,
      ),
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

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(tailnetControllerProvider);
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
    InterfaceInfo? selectedInterface;
    for (final info in state.interfaces) {
      if (info.name == _interfaceName) {
        selectedInterface = info;
        break;
      }
    }
    final interfaceSummary = _interfaceName.isEmpty
        ? '未选择网卡（仅控制 API）'
        : selectedInterface == null || selectedInterface.addresses.isEmpty
        ? _interfaceName
        : '$_interfaceName · ${selectedInterface.addresses.join(', ')}';
    final onlinePeers = (status?.peers ?? const <Peer>[])
        .where((peer) => peer.online && peer.hostname.trim().isNotEmpty)
        .toList(growable: false);

    return SingleChildScrollView(
      key: const Key('settings-page'),
      padding: const EdgeInsets.only(bottom: 28),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PageHeader(
            title: '设置',
            subtitle: '网卡绑定、节点与配置持久化',
            trailing: ActionIconButton(
              key: const Key('settings-refresh'),
              glyph: AppGlyphs.refresh,
              tooltip: '重新加载设置',
              onPressed: () async {
                if (_saving || _refreshingInterfaces) {
                  return;
                }
                try {
                  await ref
                      .read(tailnetControllerProvider.notifier)
                      .refreshSettings();
                  if (!mounted) {
                    return;
                  }
                  final latest = ref
                      .read(tailnetControllerProvider)
                      .settings
                      ?.config;
                  if (latest != null) {
                    setState(() {
                      _snapshot = latest;
                      _interfaceName = latest.interfaceName.trim();
                      _listenAddr.text = latest.listenAddr;
                      _hostname.text = latest.hostname;
                      _authKey.text = latest.authKey;
                      _controlUrl.text = latest.controlUrl;
                      _exitNode.text = latest.exitNode;
                      _acceptRoutes = latest.acceptRoutes;
                      _allowPublic = latest.allowPublic;
                      _ephemeral = latest.ephemeral;
                      _exitNodeAllowLanAccess = latest.exitNodeAllowLanAccess;
                      _feedback = const _Feedback.success('已重新加载设置');
                    });
                  }
                } catch (error) {
                  if (mounted) {
                    setState(
                      () => _feedback = _Feedback.error(
                        '重新加载失败：${errorTextOf(error)}',
                      ),
                    );
                  }
                }
              },
            ),
          ),
          if (_interfaceName.trim().isEmpty)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
              child: NoticeBanner(
                key: const Key('settings-interface-warning'),
                level: NoticeLevel.warning,
                title: '尚未选择网卡',
                message: 'tailnet 将以未配置状态运行，无法建立代理连接。请选择要绑定的网卡。',
              ),
            ),
          if (_feedback != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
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
              ),
              _FormRow(
                leading: GlyphIcon(
                  AppGlyphs.link,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('监听地址'),
                subtitle: const Text('本地 HTTP/CONNECT 代理地址，仅支持回环地址'),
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
                subtitle: const Text('可填写设备名、IP 或 auto:any（自动选择）'),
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
                    hintText: '留空不使用，或填写 auto:any',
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
            footer: 'Tailscale 控制面与节点流量使用所选网卡；不创建系统 TUN 网卡。',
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
                subtitle: const Text('可选。保存后用于自动登录，不会写入日志'),
                child: TextField(
                  key: const Key('auth-key-field'),
                  controller: _authKey,
                  enabled: !_saving,
                  obscureText: _obscureAuthKey,
                  decoration: InputDecoration(
                    hintText: 'tskey-auth-…',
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
            title: '状态目录',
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
                ),
                trailing: CopyButton(
                  text: dataDir,
                  tooltip: '复制数据目录',
                  message: '已复制数据目录',
                ),
              ),
            ],
            footer: '数据目录默认位于 %APPDATA%\\tailnet，状态目录默认位于其下的 state 子目录。',
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 0),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                TextButton(
                  key: const Key('settings-reset'),
                  onPressed: _resetDraft,
                  child: const Text('撤销更改'),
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

class _OptionPickerDialog extends StatelessWidget {
  const _OptionPickerDialog({
    required this.title,
    this.subtitle,
    required this.selectedValue,
    required this.options,
  });

  final String title;
  final String? subtitle;
  final String selectedValue;
  final List<_PickerOption> options;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final subtitle = this.subtitle;
    return Container(
      width: 448,
      constraints: const BoxConstraints(maxHeight: 500),
      clipBehavior: Clip.antiAlias,
      decoration: ShapeDecoration(
        color: SurfaceLevel.floatingOf(scheme).colorOf(scheme),
        shape: AppShape.all(AppCorner.alert),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(22, 20, 22, 8),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  title,
                  style: AppTextStyle.headline
                      .of(context, emphasized: true)
                      .copyWith(color: scheme.onSurface),
                ),
                if (subtitle != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 4),
                    child: Text(
                      subtitle,
                      style: AppTextStyle.footnote
                          .of(context)
                          .copyWith(color: scheme.onSurfaceVariant),
                    ),
                  ),
              ],
            ),
          ),
          Flexible(
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(10, 4, 10, 12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  for (final option in options)
                    _OptionTile(
                      option: option,
                      selected: option.value == selectedValue,
                      onTap: option.enabled
                          ? () => Navigator.of(context).pop(option.value)
                          : null,
                    ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _OptionTile extends StatelessWidget {
  const _OptionTile({
    required this.option,
    required this.selected,
    required this.onTap,
  });

  final _PickerOption option;
  final bool selected;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final subtitle = option.subtitle;
    final trailingLabel = option.trailingLabel;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: PressRegion(
        key: option.key,
        onTap: onTap,
        shape: AppShape.all(12),
        fill: selected
            ? scheme.primary.withValues(alpha: 0.12)
            : Colors.transparent,
        overlay: PressRegion.hoverOverlay,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      option.title,
                      style: AppTextStyle.subheadline
                          .of(context, emphasized: selected)
                          .copyWith(
                            color: option.enabled
                                ? scheme.onSurface
                                : scheme.onSurface.withValues(alpha: 0.38),
                          ),
                    ),
                    if (subtitle != null)
                      Padding(
                        padding: const EdgeInsets.only(top: 2),
                        child: Text(
                          subtitle,
                          style: AppTextStyle.footnote
                              .of(context)
                              .copyWith(color: scheme.onSurfaceVariant),
                        ),
                      ),
                  ],
                ),
              ),
              if (trailingLabel != null) ...[
                const SizedBox(width: 8),
                StatusBadge(
                  label: trailingLabel,
                  color: scheme.onSurfaceVariant,
                ),
              ],
              if (selected) ...[
                const SizedBox(width: 8),
                GlyphIcon(AppGlyphs.check, size: 18, color: scheme.primary),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
