# Original synthetic MIT F15 accepted runtime-unknown/operator-fallback fixture.
class Mystery < SomeUnknownEngineClass
  include UnknownRuntimeMixin

  # @rbs () -> String
  def pick(value)
    value || "fallback"
  end

  # @rbs () -> String
  def or_nil
    nil || "fallback"
  end

  # @rbs () -> String
  def or_truthy
    "x" || 1
  end

  # @rbs () -> String
  def and_truthy
    true && "x"
  end
end
