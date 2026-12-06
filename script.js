'use strict';

/* =========================================================
 * データ管理（todoStore）
 * ---------------------------------------------------------
 * ToDoデータの保持・追加・更新・削除だけを担当する。
 * 画面（DOM）には一切触れない。
 *
 * 各メソッドは Promise を返す async 関数にしてある。
 * 将来バックエンドと連携するときは、各メソッドの中身を
 * fetch('/api/todos', ...) などに置き換えるだけで、
 * 画面側のコードは変更せずに済む。
 * ========================================================= */
const todoStore = (() => {
  /** @type {{ id: number, title: string, completed: boolean }[]} */
  let todos = [];
  let nextId = 1;

  // 外部に内部配列をそのまま渡さないよう、コピーを返す
  const clone = (todo) => ({ ...todo });

  return {
    /** すべてのToDoを追加順で取得する */
    async getAll() {
      return todos.map(clone);
    },

    /** ToDoを追加し、追加したToDoを返す */
    async add(title) {
      const todo = { id: nextId++, title, completed: false };
      todos.push(todo);
      return clone(todo);
    },

    /** 完了／未完了を切り替え、更新後のToDoを返す */
    async toggle(id) {
      const todo = todos.find((t) => t.id === id);
      if (!todo) throw new Error(`ToDo(id=${id})が見つかりません`);
      todo.completed = !todo.completed;
      return clone(todo);
    },

    /** ToDoを削除する */
    async remove(id) {
      todos = todos.filter((t) => t.id !== id);
    },
  };
})();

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
 * 操作の受け付け（イベント処理）
 * ---------------------------------------------------------
 * ユーザー操作を受けて todoStore を呼び出し、
 * その結果を view で再描画する「つなぎ役」。
 * ========================================================= */
const form = document.getElementById('todo-form');
const input = document.getElementById('todo-input');
const list = document.getElementById('todo-list');

/** 最新データを取得して再描画する */
async function refresh() {
  view.render(await todoStore.getAll());
}

// 追加：「追加」ボタンのクリック（Enterキーでの送信も含む）
form.addEventListener('submit', async (event) => {
  event.preventDefault();

  const title = input.value.trim();
  if (title === '') {
    input.focus();
    return;
  }

  await todoStore.add(title);
  input.value = '';
  input.focus();
  await refresh();
});

// 完了切り替え・削除：一覧全体で1つのリスナーにまとめる（イベント委譲）
list.addEventListener('click', async (event) => {
  const button = event.target.closest('button');
  if (!button) return;

  const item = button.closest('.todo-item');
  const id = Number(item.dataset.id);

  if (button.classList.contains('btn-check')) {
    await todoStore.toggle(id);
    await refresh();
    return;
  }

  if (button.classList.contains('btn-delete')) {
    const title = item.querySelector('.todo-text').textContent;
    if (!window.confirm(`「${title}」を削除しますか？`)) return;

    await todoStore.remove(id);
    await refresh();
  }
});

// 初期表示
refresh();
