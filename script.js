'use strict';

/* =========================================================
 * 設定
 * ---------------------------------------------------------
 * 画面はGoサーバーから配信されるので、APIは同じサーバーに
 * 相対パス（/todos など）で送る。ローカル（localhost:8080）でも
 * render（https://〜.onrender.com）でも、そのまま動く。
 *
 * 例外として、VS Code の Live Server（ポート5500）で開いた場合だけ、
 * ローカルのGoサーバーを直接指定する（CORSで許可済み）。
 * ========================================================= */
const API_BASE = location.port === '5500' ? 'http://localhost:8080' : '';
const TOKEN_KEY = 'todo-app.token';
const EMAIL_KEY = 'todo-app.email';

/** APIが返すエラー（HTTPステータスを持つ） */
class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

/* =========================================================
 * ログイン状態の保存（authStore）
 * ---------------------------------------------------------
 * ログインで受け取ったJWTを localStorage に保存・削除する。
 * ========================================================= */
const authStore = {
  getToken() {
    return localStorage.getItem(TOKEN_KEY);
  },
  getEmail() {
    return localStorage.getItem(EMAIL_KEY) ?? '';
  },
  save(token, email) {
    localStorage.setItem(TOKEN_KEY, token);
    localStorage.setItem(EMAIL_KEY, email);
  },
  clear() {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(EMAIL_KEY);
  },
};

/* =========================================================
 * API呼び出し（api）
 * ---------------------------------------------------------
 * fetch でGoのREST APIを呼ぶ共通処理。
 * JWTが保存されていれば Authorization ヘッダーに付ける。
 * ========================================================= */
async function api(method, path, body) {
  const headers = {};
  if (body !== undefined) headers['Content-Type'] = 'application/json';

  const token = authStore.getToken();
  if (token) headers['Authorization'] = `Bearer ${token}`;

  let res;
  try {
    res = await fetch(API_BASE + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'サーバーに接続できません。サーバーが起動しているか確認してください');
  }

  if (res.status === 204) return null;

  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? `エラーが発生しました（${res.status}）`);
  }
  return data;
}

/* =========================================================
 * データ管理（todoStore）
 * ---------------------------------------------------------
 * 各メソッドがREST APIを呼び、データベースに保存する。
 * 画面（DOM）には一切触れない。
 * ========================================================= */
const todoStore = {
  /** 自分のToDoを追加順で取得する */
  getAll() {
    return api('GET', '/todos');
  },

  /** ToDoを追加し、追加したToDoを返す */
  add(title) {
    return api('POST', '/todos', { title });
  },

  /** 完了／未完了を設定し、更新後のToDoを返す */
  setCompleted(id, completed) {
    return api('PUT', `/todos/${id}`, { completed });
  },

  /** ToDoを削除する */
  remove(id) {
    return api('DELETE', `/todos/${id}`);
  },
};

/* =========================================================
 * 画面表示（view）
 * ---------------------------------------------------------
 * 受け取ったToDo配列をもとに画面を描画するだけを担当する。
 * データの変更は行わない。
 * ========================================================= */
const view = (() => {
  const listEl = document.getElementById('todo-list');
  const totalEl = document.getElementById('todo-total');
  const doneEl = document.getElementById('todo-done');
  const template = document.getElementById('todo-item-template');

  /** ToDo 1件分の li 要素を作る */
  function createItem(todo) {
    const li = template.content.firstElementChild.cloneNode(true);
    li.dataset.id = String(todo.id);
    li.dataset.completed = String(todo.completed);
    li.classList.toggle('is-done', todo.completed);

    const checkBtn = li.querySelector('.btn-check');
    checkBtn.setAttribute('aria-pressed', String(todo.completed));
    checkBtn.setAttribute(
      'aria-label',
      `「${todo.title}」を${todo.completed ? '未完了に戻す' : '完了にする'}`
    );

    // textContent を使い、入力文字列をHTMLとして解釈させない
    li.querySelector('.todo-text').textContent = todo.title;
    li.querySelector('.btn-delete').setAttribute('aria-label', `「${todo.title}」を削除`);

    return li;
  }

  return {
    /** 一覧と件数を描画する（ToDoが0件なら、CSSにより「ToDoがありません」が表示される） */
    render(todos) {
      // replaceChildren で完全に空にすることで、CSS の :empty が正しく効く
      listEl.replaceChildren(...todos.map(createItem));
      totalEl.textContent = String(todos.length);
      doneEl.textContent = String(todos.filter((t) => t.completed).length);
    },
  };
})();

/* =========================================================
 * 画面の切り替え（ログイン画面 ⇔ ToDo画面）
 * ========================================================= */
const authView = document.getElementById('auth-view');
const todoView = document.getElementById('todo-view');
const userEmailEl = document.getElementById('user-email');
const todoErrorEl = document.getElementById('todo-error');

function showAuthView(message = '') {
  todoView.hidden = true;
  authView.hidden = false;
  view.render([]);
  authErrorEl.textContent = message;
  emailInput.focus();
}

async function showTodoView() {
  authView.hidden = true;
  todoView.hidden = false;
  userEmailEl.textContent = authStore.getEmail();
  todoErrorEl.textContent = '';
  await refresh();
  input.focus();
}

/** ToDo操作でのエラー表示。JWTが無効・期限切れならログイン画面に戻す */
function handleTodoError(err) {
  if (err instanceof ApiError && err.status === 401) {
    authStore.clear();
    showAuthView('ログインの有効期限が切れました。もう一度ログインしてください');
    return;
  }
  todoErrorEl.textContent = err.message;
}

/* =========================================================
 * ログイン・会員登録
 * ========================================================= */
const authForm = document.getElementById('auth-form');
const authHeading = document.getElementById('auth-heading');
const emailInput = document.getElementById('auth-email');
const passwordInput = document.getElementById('auth-password');
const passwordHint = document.getElementById('password-hint');
const authSubmit = document.getElementById('auth-submit');
const authErrorEl = document.getElementById('auth-error');
const authSwitch = document.getElementById('auth-switch');
const authSwitchText = document.getElementById('auth-switch-text');

let authMode = 'login'; // 'login' または 'register'

function setAuthMode(mode) {
  authMode = mode;
  const isRegister = mode === 'register';
  authHeading.textContent = isRegister ? '会員登録' : 'ログイン';
  authSubmit.textContent = isRegister ? '登録する' : 'ログイン';
  authSwitchText.textContent = isRegister ? 'アカウントをお持ちの方は' : 'アカウントをお持ちでない方は';
  authSwitch.textContent = isRegister ? 'ログイン' : '会員登録';
  passwordInput.autocomplete = isRegister ? 'new-password' : 'current-password';
  passwordHint.hidden = !isRegister;
  authErrorEl.textContent = '';
}

authSwitch.addEventListener('click', () => {
  setAuthMode(authMode === 'login' ? 'register' : 'login');
  emailInput.focus();
});

authForm.addEventListener('submit', async (event) => {
  event.preventDefault();

  const email = emailInput.value.trim();
  const password = passwordInput.value;
  if (email === '' || password === '') {
    authErrorEl.textContent = 'メールアドレスとパスワードを入力してください';
    return;
  }
  if (authMode === 'register' && password.length < 8) {
    authErrorEl.textContent = 'パスワードは8文字以上にしてください';
    return;
  }

  authSubmit.disabled = true;
  authErrorEl.textContent = '';
  try {
    // 会員登録のときは、登録に続けてそのままログインする
    if (authMode === 'register') {
      await api('POST', '/auth/register', { email, password });
    }
    const { token } = await api('POST', '/auth/login', { email, password });
    authStore.save(token, email);

    passwordInput.value = '';
    setAuthMode('login');
    await showTodoView();
  } catch (err) {
    authErrorEl.textContent = err.message;
  } finally {
    authSubmit.disabled = false;
  }
});

document.getElementById('logout-button').addEventListener('click', () => {
  authStore.clear();
  showAuthView();
});

/* =========================================================
 * ToDo操作の受け付け（イベント処理）
 * ---------------------------------------------------------
 * ユーザー操作を受けて todoStore（API）を呼び出し、
 * その結果を view で再描画する「つなぎ役」。
 * ========================================================= */
const form = document.getElementById('todo-form');
const input = document.getElementById('todo-input');
const list = document.getElementById('todo-list');

/** 最新データをAPIから取得して再描画する */
async function refresh() {
  try {
    view.render(await todoStore.getAll());
  } catch (err) {
    handleTodoError(err);
  }
}

// 追加：「追加」ボタンのクリック（Enterキーでの送信も含む）
form.addEventListener('submit', async (event) => {
  event.preventDefault();

  const title = input.value.trim();
  if (title === '') {
    input.focus();
    return;
  }

  try {
    await todoStore.add(title);
    input.value = '';
    todoErrorEl.textContent = '';
  } catch (err) {
    handleTodoError(err);
    return;
  }
  input.focus();
  await refresh();
});

// 完了切り替え・削除：一覧全体で1つのリスナーにまとめる（イベント委譲）
list.addEventListener('click', async (event) => {
  const button = event.target.closest('button');
  if (!button) return;

  const item = button.closest('.todo-item');
  const id = Number(item.dataset.id);

  try {
    if (button.classList.contains('btn-check')) {
      await todoStore.setCompleted(id, item.dataset.completed !== 'true');
    } else if (button.classList.contains('btn-delete')) {
      const title = item.querySelector('.todo-text').textContent;
      if (!window.confirm(`「${title}」を削除しますか？`)) return;
      await todoStore.remove(id);
    } else {
      return;
    }
    todoErrorEl.textContent = '';
  } catch (err) {
    handleTodoError(err);
    if (err instanceof ApiError && err.status === 401) return;
  }
  await refresh();
});

/* =========================================================
 * 初期表示：JWTが保存されていればToDo画面、なければログイン画面
 * ========================================================= */
if (authStore.getToken()) {
  showTodoView();
} else {
  showAuthView();
}
