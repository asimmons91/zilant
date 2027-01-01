# Original synthetic MIT F15 available-core fixture.
class Avail
  def check(value)
    value
  end

  def containers
    values = [1, 2]
    table = {a: 1}
    range = (1..2)
    pattern = %r{a}
    [values, table, range, pattern]
  end
end
