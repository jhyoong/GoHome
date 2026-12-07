# Streaming reply

This paragraph has **bold text**, *italic text*, `inline code` and a
[link to the docs](https://example.com/docs). It wraps over several lines
when the terminal is narrow, so the renderer has to wrap it.

Setext title
============

Second level title
------------------

A paragraph that ends just before a line with a hash.
#this-is-not-a-heading because it has no space after the hash.

Steps to follow:

1. Read the file and find the function.

2. Change the loop so it stops early.

3. Run the tests again.

Nested list:

- Outer item one
  - Inner item one
  - Inner item two
- Outer item two
	with a tab-indented continuation line

```go
func main() {
	for i := 0; i < 3; i++ {
		if i%2 == 0 {
			fmt.Println("even", i)
		}
	}
}
```

| Name  | Value | Note        |
| ----- | ----: | ----------- |
| alpha |     1 | first row   |
| beta  |    22 | second row  |

> A quoted line with *emphasis*.
> A second quoted line,
and a lazy continuation line.

---

<details>
<summary>More detail</summary>
</details>

中文测试：这是一行很长的中文文本，用于检查宽字符在窄终端中的换行是否正确。

    indented code block
	tab-indented code line

Text right before a rule
***
Final paragraph after the rule, with `code` and a closing sentence.

## Second section

The second section repeats some kinds with more text, so the fixture is
long enough to show how the cost grows. Each block here is a separate
top-level child of the document.

### A third level heading

Ordered list that starts at five:

5. Fifth step with a long line of text that has to wrap when the width is only forty columns.
6. Sixth step.

7. Seventh step after a blank line, which makes the list loose.

* Star bullet one
* Star bullet two

  A second paragraph inside the star bullet.

```python
def handler(event):
	if event:
		return {"ok": True}
	return None
```

~~~
plain fenced block with tildes
	and a tab
~~~

Table with the header first and the delimiter row on the next line:

| Key | Meaning |
|-----|---------|
| q   | quit    |
| ?   | help    |

> Quote with a list:
>
> - one
> - two
>
> And a closing line.

<div>
an html block that ends at the blank line
</div>

日本語の行もあります。幅の広い文字が四十桁で正しく折り返されることを確認します。

Last words of the reply: the end.

## Notes

Here is one more paragraph with a long sentence that keeps going so that it
wraps over a few lines at both widths used by the tests, forty and eighty.

```go
type pair struct {
	key   string
	value int
}

func sum(ps []pair) (total int) {
	for _, p := range ps {
		total += p.value
	}
	return total
}
```

That is all.
