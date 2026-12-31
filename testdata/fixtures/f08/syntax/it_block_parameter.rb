# Patch 9 implicit it block parameter (original MIT fixture).
items = [1, 2, 3]
items.map { it * 2 }
items.each { puts it }
items.each { [it, it] }
nested = items.map { [10, 20].map { it + 1 } }
