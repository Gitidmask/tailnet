import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

Future<bool> ensureAdminUnlocked(BuildContext context, WidgetRef ref) async {
  final controller = ref.read(tailnetControllerProvider.notifier);
  if (controller.hasAdminSession) {
    return true;
  }
  final security = await controller.fetchSecurity();
  var setup = !security.passwordConfigured;
  if (!context.mounted) {
    return false;
  }
  String? errorText;
  while (true) {
    if (!context.mounted) {
      return false;
    }
    final result = await showFloatingDialog<_AdminPasswordInput>(
      context: context,
      child: _AdminPasswordDialog(setup: setup, initialError: errorText),
    );
    if (result == null || !context.mounted) {
      return false;
    }
    try {
      if (setup) {
        await controller.setupAdminPassword(result.password);
      } else {
        await controller.unlockAdmin(result.password);
      }
      return true;
    } on ApiException catch (error) {
      if (setup && error.statusCode == 409) {
        setup = false;
        errorText = '管理员密码已设置，请输入密码解锁';
      } else if (!setup && error.statusCode == 409) {
        setup = true;
        errorText = '管理员密码尚未设置，请设置新的管理员密码';
      } else if (error.statusCode == 403) {
        errorText = setup ? '管理员密码设置失败，请重试' : '管理员密码不正确，请重试';
      } else if (error.statusCode == 429) {
        errorText = '密码尝试次数过多，请 30 秒后重试';
      } else if (setup && error.statusCode == 400) {
        errorText = '管理员密码需为 8–256 字节且不能为空白';
      } else {
        errorText = error.message;
      }
    } catch (error) {
      errorText = errorTextOf(error);
    }
  }
}

class _AdminPasswordInput {
  const _AdminPasswordInput(this.password);

  final String password;
}

class _AdminPasswordDialog extends StatefulWidget {
  const _AdminPasswordDialog({required this.setup, this.initialError});

  final bool setup;
  final String? initialError;

  @override
  State<_AdminPasswordDialog> createState() => _AdminPasswordDialogState();
}

class _AdminPasswordDialogState extends State<_AdminPasswordDialog> {
  late final TextEditingController _password;
  late final TextEditingController _confirm;
  String? _error;

  @override
  void initState() {
    super.initState();
    _password = TextEditingController();
    _confirm = TextEditingController();
    _error = widget.initialError;
  }

  @override
  void dispose() {
    _password.dispose();
    _confirm.dispose();
    super.dispose();
  }

  void _submit() {
    final password = _password.text;
    if (password.isEmpty) {
      setState(() => _error = '请输入管理员密码');
      return;
    }
    if (widget.setup) {
      if (password.length < 8) {
        setState(() => _error = '管理员密码至少 8 个字符');
        return;
      }
      if (password != _confirm.text) {
        setState(() => _error = '两次输入的管理员密码不一致');
        return;
      }
    }
    Navigator.of(context).pop(_AdminPasswordInput(password));
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      key: const Key('admin-password-dialog'),
      title: widget.setup ? '设置管理员密码' : '管理员解锁',
      hasFields: true,
      actions: [
        TextButton(
          key: const Key('admin-password-cancel'),
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('取消'),
        ),
        FilledButton(
          key: const Key('admin-password-submit'),
          onPressed: _submit,
          child: Text(widget.setup ? '设置并继续' : '解锁'),
        ),
      ],
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            widget.setup
                ? '修改网卡、授权密钥、代理认证和出口节点前需要设置管理员密码。密码只保存为 Argon2id 哈希，忘记后可在设置页重置安全数据。'
                : '修改网卡、授权密钥、代理认证和出口节点前需要验证管理员密码。解锁仅在当前运行期间有效。',
          ),
          const SizedBox(height: 12),
          TextField(
            key: const Key('admin-password-field'),
            controller: _password,
            obscureText: true,
            autofocus: true,
            decoration: const InputDecoration(hintText: '管理员密码'),
            onSubmitted: (_) {
              if (!widget.setup) {
                _submit();
              }
            },
          ),
          if (widget.setup) ...[
            const SizedBox(height: 10),
            TextField(
              key: const Key('admin-password-confirm-field'),
              controller: _confirm,
              obscureText: true,
              decoration: const InputDecoration(hintText: '再次输入管理员密码'),
              onSubmitted: (_) => _submit(),
            ),
          ],
          if (_error != null) ...[
            const SizedBox(height: 10),
            Text(_error!, key: const Key('admin-password-error')),
          ],
        ],
      ),
    );
  }
}
