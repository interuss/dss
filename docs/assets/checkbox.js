// https://github.com/squidfunk/mkdocs-material/discussions/5235
// Remembers ticked checkboxes per page. With navigation.instant, pages are
// swapped without a reload, so ticks are restored on Material's document$
// (emitted on every page view) instead of window "load".

const LOCALSTORAGE_KEY = "checkedItems"

function readCheckedItems() {
    try {
        return JSON.parse(localStorage.getItem(LOCALSTORAGE_KEY)) || []
    } catch (e) {
        return []
    }
}

function itemKey(item) {
    const lists = Array.from(document.querySelectorAll(".task-list"))
    const listIndex = lists.indexOf(item.parentElement)
    return `${window.location.pathname}:${listIndex}:${item.textContent}`
}

document$.subscribe(() => {
    const checkedItems = readCheckedItems()
    document.querySelectorAll(".task-list-item").forEach((item) => {
        const checkbox = item.querySelector('input[type="checkbox"]')
        if (checkbox && checkedItems.includes(itemKey(item)))
            checkbox.checked = true
    })
})

document.addEventListener("click", (e) => {
    if (!e.target.matches(".task-list-item label input"))
        return
    const key = itemKey(e.target.closest(".task-list-item"))
    const checkedItems = readCheckedItems().filter(i => i !== key)
    if (e.target.checked)
        checkedItems.push(key)
    localStorage.setItem(LOCALSTORAGE_KEY, JSON.stringify(checkedItems))
})
