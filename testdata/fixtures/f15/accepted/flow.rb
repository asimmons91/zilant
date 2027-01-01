# Original synthetic MIT F15 accepted control-flow/alias/generics/blocks fixture.
TOP_LIMIT = 1 #: Integer
class Mixin
  def mixed(s)
    s
  end
end
class Flow
  @total = 0
  LIMIT = 1 #: Integer
  # @rbs (Integer?) -> Integer?
  def flow(value)
    result = if value
      total = value
      total + 1
    else
      nil
    end
    while result == 1
      result = result
    end
    for item in [1, 2]
      takes_integer(item)
    end
    case result
    when 1
      takes_optional(result)
    else
      takes_optional(nil)
    end
    begin
      takes_optional(result)
    rescue
      nil
    ensure
      @total = 1
    end
    takes_integer(LIMIT)
    takes_count(TOP_LIMIT)
    takes_count(1)
    takes_item(1)
    result
  end

  # @rbs () -> void
  def block_ok
    each { |x| x.to_s }
    mixed("ok")
  end

  # @rbs () -> String
  def call_yield
    with_yield { |x| x.to_s }
  end

  def yield_wrapper
    yield 1
  end

  # @rbs () -> Integer?
  def generic_ok
    box = GenericBox.new(1)
    box.value
  end
end
