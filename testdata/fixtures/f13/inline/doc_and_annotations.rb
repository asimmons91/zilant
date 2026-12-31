# Original synthetic MIT Zilant Inline RBS v1 fixture.
# @rbs use Player::Stats, Player::Meta as Meta
class Document
  # @rbs name: String
  # @rbs count: Integer
  # @rbs return: bool
  def check(name, count)
    true
  end

  # @rbs override
  def overridden
  end

  # @rbs %a{meta: value}
  # @rbs %a(meta)
  # @rbs %a[meta]
  # @rbs %a|meta|
  # @rbs %a<meta>
  # @rbs (Integer) -> String
  def annotated(x)
    x.to_s
  end
end
